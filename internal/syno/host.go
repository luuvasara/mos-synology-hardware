// Package syno is what the plugin knows about one Synology machine. It reads
// sysfs and the files of the synology_dx driver. Its only writes are the
// driver's bay light files. It never opens a disk, never sets a fan and has no
// way to reach the boot module, the EEPROM, firmware or bay power.
//
// Every value carries the source it was read from; a value that could not be
// read is empty and its source says why.
package syno

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Value is one fact and where it came from. An empty Value means "not known",
// never "fine".
type Value struct {
	Value  string `json:"value"`
	Source string `json:"source"`
	// Derived: worked out from what was read, not read itself.
	Derived bool `json:"derived,omitempty"`
}

// Known is a value that was read.
func Known(v, source string) Value { return Value{Value: v, Source: source} }

// Unknown is a value that could not be read, with the reason.
func Unknown(why string) Value { return Value{Source: why} }

// Reading is a named value: a fan, a temperature, a power state.
type Reading struct {
	Name  string `json:"name"`
	About string `json:"about"`
	Value
}

// Disk is what sysfs holds about a disk. Power state and temperature are not
// read here: the page takes them from MOS, which does not wake a disk for them.
type Disk struct {
	Device string `json:"device"`
	Model  Value  `json:"model"`
	Serial Value  `json:"serial"`
}

type Bay struct {
	ID       string `json:"id"` // unit:number, what locate takes
	Number   int    `json:"number"`
	Disk     *Disk  `json:"disk"` // nil: no disk seen on this bay's port
	Light    Value  `json:"light"`
	Locating bool   `json:"locating"`
	// follows names the driver's setting when the light follows the disk; Report
	// then works the light out, once the disks are placed.
	follows string
}

type Unit struct {
	ID    string    `json:"id"`
	Name  Value     `json:"name"`
	Bays  []Bay     `json:"bays"`
	Fans  []Reading `json:"fans"`
	Facts []Reading `json:"facts"`
}

type Report struct {
	Supported    bool      `json:"supported"`
	Model        Value     `json:"model"`
	Units        []Unit    `json:"units"`
	Elsewhere    []Disk    `json:"disks_without_bay"`
	Temperatures []Reading `json:"temperatures"`
	Notes        []string  `json:"notes"`
}

// Host is the machine: files under Root ("/" on a real one).
type Host struct{ Root string }

// Path joins a path under the host's root.
func (h Host) Path(p string) string { return filepath.Join(h.Root, p) }

// Read is the trimmed content of a file, or "" if it cannot be read.
func (h Host) Read(p string) string {
	b, err := os.ReadFile(h.Path(p))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

var diskName = regexp.MustCompile(`^sd[a-z]+$`)

type sysdisk struct{ device, path string }

// disks lists the SCSI and SATA disks that are not on USB.
func (h Host) disks() []sysdisk {
	entries, _ := os.ReadDir(h.Path("sys/block")) // unreadable: no disks listed, the bays say "no disk seen"
	var out []sysdisk
	for _, e := range entries {
		if !diskName.MatchString(e.Name()) {
			continue
		}
		p, err := filepath.EvalSymlinks(h.Path("sys/block/" + e.Name() + "/device"))
		if err != nil || strings.Contains(p, "/usb") {
			continue
		}
		out = append(out, sysdisk{e.Name(), p})
	}
	return out
}

// disk reads what the kernel kept from when it found the disk: no command goes
// to the disk for this.
func (h Host) disk(d sysdisk) Disk {
	dev := "sys/block/" + d.device + "/device/"
	out := Disk{Device: d.device, Model: Unknown("sysfs has no model"), Serial: Unknown("sysfs has no serial (vpd_pg80)")}
	if m := h.Read(dev + "model"); m != "" {
		out.Model = Known(m, "/"+dev+"model")
	}
	// VPD page 0x80: four bytes of header, the last of them the length.
	if b, err := os.ReadFile(h.Path(dev + "vpd_pg80")); err == nil && len(b) > 4 {
		n := min(4+int(b[3]), len(b))
		if s := printable(string(b[4:n])); s != "" {
			out.Serial = Known(s, "/"+dev+"vpd_pg80")
		}
	}
	return out
}

func printable(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e {
			return -1
		}
		return r
	}, s))
}

// Report builds what the page shows.
func (s Synology) Report() Report {
	r := Report{Units: []Unit{}, Elsewhere: []Disk{}, Notes: []string{}, Temperatures: s.Host.temperatures()}
	r.Model, r.Supported = s.Model()
	if r.Supported {
		r.Units = s.Units()
	}
	loose := map[string][]string{} // reason -> devices, one note each
	for _, d := range s.Host.disks() {
		disk := s.Host.disk(d)
		id, why := "", ""
		if r.Supported {
			id, why = s.place(d)
		}
		if b := find(r.Units, id); b != nil && b.Disk == nil {
			b.Disk = &disk
			continue
		} else if id != "" {
			why = "bay " + id + " is not listed or already taken"
		}
		r.Elsewhere = append(r.Elsewhere, disk)
		if why != "" {
			loose[why] = append(loose[why], d.device)
		}
	}
	for u := range r.Units {
		for i := range r.Units[u].Bays {
			r.Units[u].Bays[i].deriveLight()
		}
	}
	for _, why := range slices.Sorted(maps.Keys(loose)) {
		r.Notes = append(r.Notes, strings.Join(loose[why], ", ")+": no bay ("+why+")")
	}
	return r
}

// deriveLight says what a light that follows the disk shows. The driver gives
// only the setting, not the lamp: the state comes from whether a disk is seen.
func (b *Bay) deriveLight() {
	if b.follows == "" {
		return
	}
	state := "dark (no disk in this bay)"
	if b.Disk != nil {
		state = "green (disk in the bay)"
	}
	b.Light = Value{Value: state, Source: b.follows + " and the disks seen (derived, not read from the lamp)", Derived: true}
}

func find(units []Unit, id string) *Bay {
	for u := range units {
		for b := range units[u].Bays {
			if units[u].Bays[b].ID == id {
				return &units[u].Bays[b]
			}
		}
	}
	return nil
}

// newBays numbers n bays of a unit, lights not known until the driver says.
func newBays(unit string, n int, why string) []Bay {
	out := make([]Bay, n)
	for i := range out {
		out[i] = Bay{ID: unit + ":" + strconv.Itoa(i+1), Number: i + 1, Light: Unknown(why)}
	}
	return out
}

// temperatures are the board and CPU sensors the kernel offers.
func (h Host) temperatures() []Reading {
	out := []Reading{}
	dirs, _ := filepath.Glob(h.Path("sys/class/hwmon/hwmon*")) // the pattern is fixed, so no error
	sort.Strings(dirs)
	for _, d := range dirs {
		rel := "sys/class/hwmon/" + filepath.Base(d)
		name := h.Read(rel + "/name")
		if name == "drivetemp" { // reading it sends a command to the disk and can wake it
			continue
		}
		inputs, _ := filepath.Glob(filepath.Join(d, "temp*_input"))
		for _, in := range inputs {
			file := rel + "/" + filepath.Base(in)
			v, err := strconv.Atoi(h.Read(file))
			if err != nil {
				continue
			}
			label := h.Read(strings.TrimSuffix(file, "_input") + "_label")
			if label == "" {
				label = strings.TrimSuffix(filepath.Base(in), "_input")
			}
			out = append(out, Reading{Name: name + ": " + label, Value: Known(strconv.Itoa(v/1000)+" °C", "/"+file)})
		}
	}
	return out
}
