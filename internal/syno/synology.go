package syno

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	drv  = "sys/kernel/synology_dx"
	unit = drv + "/unit"
)

// dsStart: the first bay, counted from 0, of each of the three 88SE9215.
var dsStart = map[string]int{"0000:03:00.0": 0, "0000:05:00.0": 4, "0000:06:00.0": 8}

// Synology reads one host.
type Synology struct{ Host Host }

// The DS2415+ firmware identity, as the kernel showed it on the unit (BIOS
// M.211). It is the name of an Intel reference board, which other machines
// carry too, so the SATA controllers must match as well.
const (
	dmiVendor  = "Insyde"
	dmiProduct = "MohonPeak"
)

// Model recognises the DS2415+. On anything else ok is false, the value's source
// says why, and nothing is driven.
func (s Synology) Model() (Value, bool) {
	vendor, product := s.Host.Read("sys/class/dmi/id/sys_vendor"), s.Host.Read("sys/class/dmi/id/product_name")
	if vendor == "" && product == "" {
		return Unknown("This machine gives no firmware identity (DMI: /sys/class/dmi/id), so it cannot be told what it is. A DS2415+ gives it when its kernel was started with the firmware's EFI tables."), false
	}
	if vendor != dmiVendor || product != dmiProduct {
		return Unknown(fmt.Sprintf("This machine's firmware calls it %q %q (DMI: /sys/class/dmi/id). Only a DS2415+ is known, which calls itself %q %q.", vendor, product, dmiVendor, dmiProduct)), false
	}
	count := map[string]int{}
	devs, _ := filepath.Glob(s.Host.Path("sys/bus/pci/devices/*")) // the pattern is fixed, so no error
	for _, d := range devs {
		count[s.pciID("sys/bus/pci/devices/"+filepath.Base(d))]++
	}
	if count["8086:1f0c"] >= 1 && count["1b4b:9215"] == 3 && count["1b4b:9235"] == 1 {
		return Known("DS2415+", "/sys/class/dmi/id (Insyde MohonPeak) and the PCI controllers in /sys/bus/pci/devices: Atom C2000, three 88SE9215, one 88SE9235"), true
	}
	return Unknown(fmt.Sprintf("The firmware identity fits, but the SATA controllers do not: a DS2415+ has three Marvell 88SE9215 and one 88SE9235, this machine has %d and %d (/sys/bus/pci/devices).", count["1b4b:9215"], count["1b4b:9235"])), false
}

func (s Synology) pciID(dir string) string {
	v, d := s.Host.Read(dir+"/vendor"), s.Host.Read(dir+"/device")
	return strings.TrimPrefix(v, "0x") + ":" + strings.TrimPrefix(d, "0x")
}

// expansion is the model of the attached unit as the driver identifies it.
func (s Synology) expansion() (model string, known bool) {
	model = s.Host.Read(unit + "/model")
	return model, model == "DX1215" && s.Host.Read(unit+"/unique") == "0x13"
}

func (s Synology) reading(name, about, file string, text map[string]string) Reading {
	v := s.Host.Read(file)
	if t, ok := text[v]; ok {
		return Reading{name, about, Known(t, "/"+file)}
	}
	return Reading{name, about, Unknown("/" + file + " gives no value")}
}

// Units lists the main unit and, if anything shows one, the expansion unit.
func (s Synology) Units() []Unit {
	main := Unit{ID: "main", Name: Known("DS2415+ main unit", "PCI controllers"),
		Bays: newBays("main", 12, "synology_dx driver not loaded"),
		Fans: []Reading{{Name: "Rear fans",
			About: "The two fans at the back of the DS2415+. The board's microcontroller drives them and gives no speed reading. This plugin does not talk to it, so it can neither set nor read these fans.",
			Value: Unknown("this plugin can neither set nor read them")}},
		Facts: []Reading{}}
	s.dsLights(main.Bays)
	out := []Unit{main}

	model, known := s.expansion()
	loaded := s.Host.Read(unit+"/model") != ""
	if !loaded && len(s.Hosts()) == 0 {
		return out
	}
	x := Unit{ID: "expansion", Bays: []Bay{}, Fans: []Reading{}, Facts: []Reading{}}
	switch {
	case known:
		x.Name = Known(model, "/"+unit+"/model")
		x.Bays = newBays("expansion", 12, "no light state from the driver")
		s.dxLights(x.Bays)
		x.Fans = []Reading{
			s.reading("Fan level", "One level for both fans of the DX1215: low, middle or full. There is no speed reading. The plugin reads it and never sets it.",
				unit+"/fan_level", map[string]string{"full": "full", "middle": "middle", "low": "low", "stop": "stopped"}),
			s.reading("Fan 1", "The unit's own failure signal for this fan.", unit+"/fan1_fail", map[string]string{"0": "no failure reported", "1": "FAILED"}),
			s.reading("Fan 2", "The unit's own failure signal for this fan.", unit+"/fan2_fail", map[string]string{"0": "no failure reported", "1": "FAILED"}),
		}
		x.Facts = []Reading{s.reading("Power", "Whether the expansion unit is switched on. Off with the cable in is shown as connected, switched off.",
			unit+"/power_on", map[string]string{"1": "on", "0": "connected, switched off"})}
	default:
		x.Name = Unknown("a port multiplier of an expansion unit is attached; the synology_dx driver does not identify it, so its bays are not numbered")
	}
	return append(out, x)
}

func (s Synology) dsLights(list []Bay) {
	pch := s.Host.Read(drv + "/ds/pch_led_enable")
	for pci, first := range dsStart {
		dir := drv + "/ds/" + pci
		en, fault := s.Host.Read(dir+"/leds_enabled"), s.Host.Read(dir+"/fault_mask")
		locate := s.Host.Read(dir + "/locate")
		for i := range 4 {
			b := &list[first+i]
			switch {
			case en == "0":
				b.Light = Known("off (bay lights switched off)", "/"+dir+"/leds_enabled")
			case en != "1":
				continue
			case bit(locate, i):
				b.Light = Known("locate: orange blinking", "/"+dir+"/locate")
			case bit(fault, i) && pch == "1":
				b.Light = Known("orange (fault)", "/"+dir+"/fault_mask")
			case bit(fault, i):
				b.Light = Known("fault set, but orange cannot light", "/"+drv+"/ds/pch_led_enable")
			default:
				b.follows = "/" + dir + "/leds_enabled"
			}
		}
	}
}

func bit(mask string, i int) bool {
	n, err := strconv.Atoi(mask)
	return err == nil && n>>i&1 == 1
}

// dxHosts maps the port multiplier number (EMID) to the driver's host folder.
func (s Synology) dxHosts() map[int]string {
	out := map[int]string{}
	dirs, _ := filepath.Glob(s.Host.Path(drv + "/host*"))
	for _, d := range dirs {
		dir := drv + "/" + filepath.Base(d)
		if n, err := strconv.Atoi(s.Host.Read(dir + "/emid")); err == nil && n >= 0 && n <= 3 {
			out[n] = dir
		}
	}
	return out
}

func (s Synology) dxLights(list []Bay) {
	for emid, dir := range s.dxHosts() {
		mask, fault := s.Host.Read(dir+"/led_mask"), s.Host.Read(dir+"/fault")
		for i := range 3 {
			b := &list[3*emid+i]
			switch {
			case mask == "1":
				b.Light = Known("off (bay lights switched off)", "/"+dir+"/led_mask")
			case mask != "0":
			case bit(fault, i):
				b.Light = Known("orange", "/"+dir+"/fault")
			default:
				b.follows = "/" + dir + "/led_mask"
			}
		}
	}
}

var (
	pciPart    = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`)
	ataPart    = regexp.MustCompile(`^ata([0-9]{1,3})$`)
	targetPart = regexp.MustCompile(`^target[0-9]+:([0-9]+):[0-9]+$`)
)

// Place reads the bay from the disk's place on the controllers.
func (s Synology) place(d sysdisk) (string, string) {
	var pci, ata, ataDir string
	channel := 0
	rel := strings.TrimPrefix(d.path, s.realRoot())
	prefix := ""
	for part := range strings.SplitSeq(strings.Trim(rel, "/"), "/") {
		prefix = filepath.Join(prefix, part)
		if pciPart.MatchString(part) {
			pci = prefix
		} else if m := ataPart.FindStringSubmatch(part); m != nil {
			ata, ataDir = m[1], prefix
		} else if m := targetPart.FindStringSubmatch(part); m != nil {
			channel, _ = strconv.Atoi(m[1])
		}
	}
	if ata == "" || pci == "" {
		return "", "not on a SATA port"
	}
	port, err := strconv.Atoi(s.Host.Read("sys/class/ata_port/ata" + ata + "/port_no"))
	if err != nil || port < 1 || port > 4 {
		return "", "port number not readable (/sys/class/ata_port/ata" + ata + "/port_no)"
	}
	id := s.pciID(pci)
	_, err = os.Stat(s.Host.Path(ataDir + "/link" + ata + ".0"))
	switch multiplier := err == nil; {
	case id == "1b4b:9235" || multiplier:
		if _, known := s.expansion(); !known {
			return "", "expansion unit not identified, so its bay numbering is not known"
		}
		if channel > 2 {
			return "", "port multiplier port beyond the three bays"
		}
		return "expansion:" + strconv.Itoa(3*(port-1)+channel+1), ""
	case id == "1b4b:9215":
		first, ok := dsStart[filepath.Base(pci)]
		if !ok {
			return "", "controller is not at a known bay address"
		}
		return "main:" + strconv.Itoa(first+port), ""
	}
	return "", "not on a bay controller"
}

func (s Synology) realRoot() string {
	r, err := filepath.EvalSymlinks(s.Host.Root)
	if err != nil {
		return s.Host.Root
	}
	return r
}

func (s Synology) write(file, value string) error {
	// O_TRUNC without O_CREATE: a missing driver file is an error, never a new file.
	f, err := os.OpenFile(s.Host.Path(file), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	return errors.Join(err, f.Close())
}

func (s Synology) setBit(file string, i int, on bool) error {
	n, err := strconv.Atoi(s.Host.Read(file))
	if err != nil {
		return fmt.Errorf("/%s cannot be read", file)
	}
	if on {
		n |= 1 << i
	} else {
		n &^= 1 << i
	}
	return s.write(file, strconv.Itoa(n))
}

// Lamp is the orange light of a bay. The main unit's blinks in the driver
// (0.7.0 or later); the expansion unit has no blink, so it is switched in turn.
func (s Synology) Lamp(id string) (func(bool) error, time.Duration, error) {
	if _, ok := s.Model(); !ok {
		return nil, 0, errors.New("not a known Synology model")
	}
	unitID, num, _ := strings.Cut(id, ":")
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || n > 12 {
		return nil, 0, fmt.Errorf("no bay %q", id)
	}
	i := n - 1
	switch unitID {
	case "main":
		for pci, first := range dsStart {
			if i < first || i >= first+4 {
				continue
			}
			dir := drv + "/ds/" + pci
			if s.Host.Read(dir+"/leds_enabled") != "1" {
				return nil, 0, errors.New("the bay lights are not driven: synology_dx is not loaded or bay lights are off; turn Bay lights on (the driver loads only with an expansion unit attached)")
			}
			if s.Host.Read(dir+"/locate") == "" {
				return nil, 0, errors.New("this driver has no locate blink; install a driver package with synology_dx 0.7.0 or later")
			}
			return func(on bool) error { return s.setBit(dir+"/locate", i-first, on) }, 0, nil
		}
	case "expansion":
		dir, ok := s.dxHosts()[i/3]
		if _, known := s.expansion(); !known || !ok || s.Host.Read(dir+"/led_mask") != "0" {
			return nil, 0, errors.New("the bay lights are not driven: no identified expansion unit, or bay lights are off; check that the unit is on and turn Bay lights on")
		}
		return func(on bool) error { return s.setBit(dir+"/fault", i%3, on) }, 2 * time.Second, nil
	}
	return nil, 0, fmt.Errorf("no bay %q", id)
}

// Hosts are the SCSI hosts that carry a port multiplier of an expansion unit,
// which is what the driver takes as hosts=.
func (s Synology) Hosts() []int {
	var out []int
	dirs, _ := filepath.Glob(s.Host.Path("sys/class/scsi_host/host*"))
	for _, d := range dirs {
		name := filepath.Base(d)
		if s.Host.Read("sys/class/scsi_host/"+name+"/proc_name") != "ahci" {
			continue
		}
		real, err := filepath.EvalSymlinks(d)
		if err != nil {
			continue
		}
		m := ataInPath.FindStringSubmatch(real)
		if m == nil {
			continue
		}
		links, _ := filepath.Glob(s.Host.Path("sys/class/ata_link/link" + m[1] + ".*"))
		if len(links) == 0 {
			continue
		}
		// The multiplier's id as libata read it: device in the upper half.
		id, _, _ := strings.Cut(s.Host.Read("sys/class/ata_device/dev"+m[1]+".0/gscr"), " ")
		if len(id) == 8 && id != "97051b4b" {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(name, "host")); err == nil {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

var ataInPath = regexp.MustCompile(`/ata([0-9]+)/`)
