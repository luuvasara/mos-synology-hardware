package syno

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A made-up DS2415+ with a DX1215, laid out as sysfs shows the real one.
type tree struct {
	t    *testing.T
	root string
}

func (f tree) put(path, content string) {
	f.t.Helper()
	p := filepath.Join(f.root, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(content), 0o644)); err != nil {
		f.t.Fatal(err)
	}
}

func (f tree) read(path string) string {
	b, err := os.ReadFile(filepath.Join(f.root, path))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f tree) pci(addr, vendor, device string) {
	f.put("sys/bus/pci/devices/"+addr+"/vendor", "0x"+vendor+"\n")
	f.put("sys/bus/pci/devices/"+addr+"/device", "0x"+device+"\n")
	f.put("sys/devices/pci0000:00/"+addr+"/vendor", "0x"+vendor+"\n")
	f.put("sys/devices/pci0000:00/"+addr+"/device", "0x"+device+"\n")
}

// disk puts sdX behind a controller; pmp < 0 is a port without a multiplier.
func (f tree) disk(dev, pci string, ata, port, pmp int, serial string) {
	f.t.Helper()
	a := "ata" + strconv.Itoa(ata)
	base := "devices/pci0000:00/" + pci + "/" + a
	f.put("sys/class/ata_port/"+a+"/port_no", strconv.Itoa(port))
	ch := max(pmp, 0)
	if pmp >= 0 {
		f.put("sys/"+base+"/link"+strconv.Itoa(ata)+".0/x", "")
	}
	scsi := base + "/host9/target9:" + strconv.Itoa(ch) + ":0/9:" + strconv.Itoa(ch) + ":0:0"
	f.put("sys/"+scsi+"/model", "MADE UP "+dev+"\n")
	f.put("sys/"+scsi+"/vpd_pg80", "\x00\x80\x00"+string(rune(len(serial)))+serial)
	f.put("sys/block/"+dev+"/x", "")
	if err := os.Symlink("../../"+scsi, filepath.Join(f.root, "sys/block", dev, "device")); err != nil {
		f.t.Fatal(err)
	}
}

func machine(t *testing.T) (tree, Synology) {
	f := tree{t, t.TempDir()}
	f.put("sys/class/dmi/id/sys_vendor", "Insyde\n")
	f.put("sys/class/dmi/id/product_name", "MohonPeak\n")
	f.pci("0000:00:00.0", "8086", "1f0c")
	for _, a := range []string{"0000:03:00.0", "0000:05:00.0", "0000:06:00.0"} {
		f.pci(a, "1b4b", "9215")
		dir := "sys/kernel/synology_dx/ds/" + a + "/"
		f.put(dir+"leds_enabled", "1")
		f.put(dir+"fault_mask", "0")
		f.put(dir+"locate", "0")
	}
	f.pci("0000:07:00.0", "1b4b", "9235")
	f.put("sys/kernel/synology_dx/ds/pch_led_enable", "1")
	for k, v := range map[string]string{"model": "DX1215", "unique": "0x13", "fan_level": "low", "fan1_fail": "0",
		"fan2_fail": "1", "power_on": "1", "dx_leds_enabled": "1"} {
		f.put("sys/kernel/synology_dx/unit/"+k, v+"\n")
	}
	for emid := range 4 {
		dir := "sys/kernel/synology_dx/host" + strconv.Itoa(18+emid) + "/"
		f.put(dir+"emid", strconv.Itoa(emid))
		f.put(dir+"led_mask", "0")
		f.put(dir+"fault", "0")
	}
	f.disk("sda", "0000:03:00.0", 7, 1, -1, "AAA111")
	f.disk("sdb", "0000:06:00.0", 16, 2, -1, "BBB222")
	f.disk("sdc", "0000:07:00.0", 20, 2, 0, "CCC333") // expansion bay 4
	f.disk("sdd", "0000:00:18.0", 5, 1, -1, "DDD444") // not on a bay controller
	f.pci("0000:00:18.0", "8086", "1f32")
	return f, Synology{Host{Root: f.root}}
}

func bay(t *testing.T, r Report, id string) Bay {
	t.Helper()
	for _, u := range r.Units {
		for _, b := range u.Bays {
			if b.ID == id {
				return b
			}
		}
	}
	t.Fatalf("no bay %s", id)
	return Bay{}
}

func TestBays(t *testing.T) {
	f, s := machine(t)
	f.put("sys/kernel/synology_dx/ds/0000:06:00.0/fault_mask", "2")
	f.put("sys/class/hwmon/hwmon0/name", "coretemp")
	f.put("sys/class/hwmon/hwmon0/temp2_input", "41000")
	f.put("sys/class/hwmon/hwmon1/name", "drivetemp")
	f.put("sys/class/hwmon/hwmon1/temp1_input", "30000")
	r := s.Report()
	if r.Model.Value != "DS2415+" || len(r.Units) != 2 || r.Units[1].Name.Value != "DX1215" {
		t.Fatalf("units: %+v", r)
	}
	for id, serial := range map[string]string{"main:1": "AAA111", "main:10": "BBB222", "expansion:4": "CCC333"} {
		b := bay(t, r, id)
		if b.Disk == nil || b.Disk.Serial.Value != serial || !strings.HasSuffix(b.Disk.Serial.Source, "vpd_pg80") {
			t.Errorf("%s: %+v", id, b.Disk)
		}
	}
	if b := bay(t, r, "main:10"); b.Light.Value != "orange (fault)" {
		t.Errorf("light %+v", b.Light)
	}
	// A light that follows the disk is derived from the disk that is seen: an
	// empty bay is not called green.
	for _, id := range []string{"main:1", "expansion:4"} {
		if l := bay(t, r, id).Light; !strings.HasPrefix(l.Value, "green") || !l.Derived || !strings.Contains(l.Source, "derived") {
			t.Errorf("%s with a disk: %+v", id, l)
		}
	}
	for _, id := range []string{"main:2", "expansion:1"} {
		b := bay(t, r, id)
		if b.Disk != nil || !strings.HasPrefix(b.Light.Value, "dark") || !b.Light.Derived {
			t.Errorf("%s empty: %+v", id, b)
		}
	}
	// Faults are read from the driver, not derived.
	if bay(t, r, "main:10").Light.Derived {
		t.Error("a fault called derived")
	}
	for _, f := range r.Units[0].Fans {
		if f.About == "" {
			t.Errorf("%s has no explanation", f.Name)
		}
	}
	if len(r.Elsewhere) != 1 || r.Elsewhere[0].Device != "sdd" {
		t.Errorf("elsewhere %+v", r.Elsewhere)
	}
	if got := r.Units[1].Fans[2].Value.Value; got != "FAILED" {
		t.Errorf("fan 2 %q", got)
	}
	if len(r.Temperatures) != 1 || r.Temperatures[0].Value.Value != "41 °C" {
		t.Errorf("temperatures %+v", r.Temperatures)
	}
}

// With the bay lights switched off no bay is called green or derived.
func TestLightsOff(t *testing.T) {
	f, s := machine(t)
	for _, pci := range []string{"0000:03:00.0", "0000:05:00.0", "0000:06:00.0"} {
		f.put("sys/kernel/synology_dx/ds/"+pci+"/leds_enabled", "0")
	}
	for _, d := range s.dxHosts() {
		f.put(d+"/led_mask", "1")
	}
	r := s.Report()
	for _, id := range []string{"main:1", "main:2", "expansion:4", "expansion:1"} {
		if l := bay(t, r, id).Light; l.Value != "off (bay lights switched off)" || l.Derived || l.Source == "" {
			t.Errorf("%s: %+v", id, l)
		}
	}
}

func TestNoDriverSaysNotKnown(t *testing.T) {
	f, s := machine(t)
	if err := os.RemoveAll(filepath.Join(f.root, "sys/kernel")); err != nil {
		t.Fatal(err)
	}
	r := s.Report()
	if len(r.Units) != 1 || bay(t, r, "main:1").Light.Value != "" || bay(t, r, "main:1").Light.Source == "" {
		t.Fatalf("%+v", r.Units)
	}
	// The expansion disk is shown, without a bay number.
	if len(r.Elsewhere) != 2 {
		t.Errorf("%+v", r.Elsewhere)
	}
}

// Each way of being another machine gives its own reason, and nothing is
// numbered, driven or loaded there.
func TestUnknownHardware(t *testing.T) {
	for name, c := range map[string]struct {
		change func(tree)
		reason string
	}{
		"no DMI":            {func(f tree) { os.RemoveAll(filepath.Join(f.root, "sys/class/dmi")) }, "gives no firmware identity"},
		"another vendor":    {func(f tree) { f.put("sys/class/dmi/id/sys_vendor", "QNAP\n") }, `calls it "QNAP" "MohonPeak"`},
		"another board":     {func(f tree) { f.put("sys/class/dmi/id/product_name", "Other\n") }, `calls it "Insyde" "Other"`},
		"other controllers": {func(f tree) { f.put("sys/bus/pci/devices/0000:07:00.0/device", "0x1234\n") }, "this machine has 3 and 0"},
	} {
		t.Run(name, func(t *testing.T) {
			f, s := machine(t)
			c.change(f)
			r := s.Report()
			if r.Supported || r.Model.Value != "" || !strings.Contains(r.Model.Source, c.reason) || len(r.Units) != 0 || len(r.Elsewhere) != 4 {
				t.Fatalf("%+v", r)
			}
			ran := false
			l := Loader{Synology: s, Modules: t.TempDir(), Dir: t.TempDir(),
				Run: func(context.Context, string, ...string) (string, error) { ran = true; return "", nil }}
			msg, err := l.Apply(context.Background(), true)
			if err != nil || ran || !strings.Contains(msg, "Nothing loaded") || !strings.Contains(msg, c.reason) {
				t.Errorf("%q %v ran=%v", msg, err, ran)
			}
			if _, _, err := s.Lamp("main:1"); err == nil {
				t.Error("a lamp on unknown hardware")
			}
		})
	}
}

// The report follows the disks: a swap shows at the next look.
func TestReportFollowsDisks(t *testing.T) {
	f, s := machine(t)
	if got := bay(t, s.Report(), "main:1").Disk.Serial.Value; got != "AAA111" {
		t.Fatal(got)
	}
	f.put("sys/devices/pci0000:00/0000:03:00.0/ata7/host9/target9:0:0/9:0:0:0/vpd_pg80", "\x00\x80\x00\x06NEW999")
	if got := bay(t, s.Report(), "main:1").Disk.Serial.Value; got != "NEW999" {
		t.Error(got)
	}
	if err := os.RemoveAll(filepath.Join(f.root, "sys/block/sda")); err != nil {
		t.Fatal(err)
	}
	if d := bay(t, s.Report(), "main:1").Disk; d != nil {
		t.Errorf("pulled disk still shown: %+v", d)
	}
}

// The disks are never opened: there is no /dev in the made-up machine, and the
// sensor that would send a command to a disk is left out.
func TestDiskSensorNotRead(t *testing.T) {
	f, s := machine(t)
	f.put("sys/class/hwmon/hwmon1/name", "drivetemp")
	f.put("sys/class/hwmon/hwmon1/temp1_input", "30000")
	if r := s.Report(); len(r.Temperatures) != 0 {
		t.Errorf("%+v", r.Temperatures)
	}
}

func TestLocate(t *testing.T) {
	f, s := machine(t)
	now := time.Unix(1000, 0)
	var seen []string
	l := Locator{Dir: t.TempDir(), Lamp: s, Now: func() time.Time { return now }}
	l.Tick = func(_ context.Context, d time.Duration) {
		now = now.Add(d)
		seen = append(seen, f.read("sys/kernel/synology_dx/host19/fault"))
	}
	for _, bad := range []struct {
		id string
		s  int
	}{{"main:13", 5}, {"main:0", 5}, {"x", 5}, {"main:1", 0}, {"main:1", 301}} {
		if _, err := l.Start(bad.id, bad.s); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	// Main unit: one bit of the controller's mask, and it stops by itself.
	tok, err := l.Start("main:6", 3)
	if err != nil || f.read("sys/kernel/synology_dx/ds/0000:05:00.0/locate") != "2" {
		t.Fatal(err)
	}
	if err := l.Run(context.Background(), "main:6", tok); err != nil || f.read("sys/kernel/synology_dx/ds/0000:05:00.0/locate") != "0" {
		t.Fatal("still on", err)
	}
	// Expansion unit: switched in turn, ends dark.
	seen = nil
	if tok, err = l.Start("expansion:4", 6); err != nil {
		t.Fatal(err)
	}
	if err := l.Run(context.Background(), "expansion:4", tok); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, []string{"1", "0", "1"}) || f.read("sys/kernel/synology_dx/host19/fault") != "0" {
		t.Errorf("blink %v", seen)
	}
	// A second start takes the bay over: the first runner leaves it alone.
	first, _ := l.Start("main:1", 60)
	now = now.Add(time.Second)
	if _, err = l.Start("main:1", 60); err != nil {
		t.Fatal(err)
	}
	if err := l.Run(context.Background(), "main:1", first); err != nil || f.read("sys/kernel/synology_dx/ds/0000:03:00.0/locate") != "1" {
		t.Error("the old runner switched the new light off", err)
	}
	// Its runner gone, the light is put out by the next look after the deadline.
	now = now.Add(2 * time.Minute)
	active, err := l.Active(false)
	if err != nil || len(active) != 0 || f.read("sys/kernel/synology_dx/ds/0000:03:00.0/locate") != "0" {
		t.Error("stale light left on", active, err)
	}
}

// loading is a machine with an expansion unit, no driver yet, and a stand-in
// for insmod and rmmod that makes the module appear and go.
func loading(t *testing.T) (tree, Loader, *[]string) {
	f, s := machine(t)
	if err := os.RemoveAll(filepath.Join(f.root, "sys/kernel")); err != nil {
		t.Fatal(err)
	}
	f.put("proc/sys/kernel/osrelease", "6.18.66-mos\n")
	f.put("proc/kallsyms", "ffffffff81abcdef t ata_exec_internal\n")
	real := "sys/devices/pci0000:00/0000:07:00.0/ata20/host19/scsi_host/host19"
	f.put(real+"/proc_name", "ahci\n")
	f.put("sys/class/scsi_host/x", "")
	if err := os.Symlink("../../devices/pci0000:00/0000:07:00.0/ata20/host19/scsi_host/host19", filepath.Join(f.root, "sys/class/scsi_host/host19")); err != nil {
		t.Fatal(err)
	}
	f.put("sys/class/ata_link/link20.0/x", "")
	f.put("sys/class/ata_device/dev20.0/gscr", "97051b4b 0\n")
	mods := tree{t, t.TempDir()}
	mods.put("6.18.66-mos/synology_dx.ko", "made up")
	calls := &[]string{}
	l := Loader{Synology: s, Modules: mods.root, Dir: t.TempDir(), Insmod: "insmod", Rmmod: "rmmod"}
	l.Run = func(_ context.Context, name string, args ...string) (string, error) {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		if name == "insmod" {
			f.put("sys/module/synology_dx/srcversion", "ABC\n")
		} else {
			os.RemoveAll(filepath.Join(f.root, "sys/module/synology_dx"))
		}
		return "", nil
	}
	return f, l, calls
}

func TestLoadAndUnload(t *testing.T) {
	_, l, calls := loading(t)
	ctx := context.Background()
	if d := l.State(); d.State != "ready" {
		t.Errorf("%+v", d)
	}
	if msg, err := l.Apply(ctx, true); err != nil || !strings.Contains(msg, "bay lights on") {
		t.Fatal(msg, err)
	}
	want := "insmod " + l.Modules + "/6.18.66-mos/synology_dx.ko hosts=19 exec_internal=0xffffffff81abcdef ds_leds=1"
	if !slices.Equal(*calls, []string{want}) {
		t.Fatalf("calls %q", *calls)
	}
	if d := l.State(); d.State != "loaded" || !d.Ours {
		t.Errorf("%+v", d)
	}
	// Again: nothing is loaded twice.
	if _, err := l.Apply(ctx, true); err != nil || len(*calls) != 1 {
		t.Error(err, *calls)
	}
	if msg, err := l.Unload(ctx); err != nil || (*calls)[1] != "rmmod synology_dx" {
		t.Error(msg, err, *calls)
	}
}

// A driver somebody else loaded is used and never unloaded.
func TestForeignDriverStays(t *testing.T) {
	f, l, calls := loading(t)
	f.put("sys/module/synology_dx/srcversion", "ABC\n")
	if d := l.State(); d.State != "loaded" || d.Ours {
		t.Errorf("%+v", d)
	}
	if msg, err := l.Unload(context.Background()); err != nil || len(*calls) != 0 || !strings.Contains(msg, "left loaded") {
		t.Error(msg, err, *calls)
	}
}

// After a MOS upgrade to a kernel without a build nothing is loaded and no file
// of the driver is written.
func TestNoBuildForKernel(t *testing.T) {
	f, l, calls := loading(t)
	f.put("proc/sys/kernel/osrelease", "7.0.0-mos\n")
	_, err := l.Apply(context.Background(), true)
	if err == nil || !strings.Contains(err.Error(), "no synology_dx driver for kernel 7.0.0-mos (it has: 6.18.66-mos)") || len(*calls) != 0 {
		t.Error(err, *calls)
	}
	if d := l.State(); d.State != "no_build" || !strings.Contains(d.Message, "never sets them") {
		t.Errorf("%+v", d)
	}
	for _, bad := range []string{"", "..", "../6.18.66-mos", ".", "a/b"} {
		if l.module(bad) != "" {
			t.Errorf("%q gives a module", bad)
		}
	}
}

func TestNoExpansionUnit(t *testing.T) {
	f, l, calls := loading(t)
	f.put("sys/class/scsi_host/host19/proc_name", "usb-storage\n")
	if msg, err := l.Apply(context.Background(), true); err != nil || len(*calls) != 0 || !strings.Contains(msg, "No expansion unit") {
		t.Error(msg, err, *calls)
	}
}

func TestLights(t *testing.T) {
	f, s := machine(t)
	if err := s.lights(false); err != nil {
		t.Fatal(err)
	}
	if f.read("sys/kernel/synology_dx/ds/0000:05:00.0/leds_enabled") != "0" || f.read("sys/kernel/synology_dx/unit/dx_leds_enabled") != "0" {
		t.Error("not off")
	}
}

func TestBadges(t *testing.T) {
	f, s := machine(t)
	f.put("sys/block/sda/dev", "8:0\n")
	f.put("run/udev/data/b8:0", "E:ID_SERIAL=MADE_UP_AAA111\nE:ID_SERIAL_SHORT=AAA111\nE:ID_WWN_WITH_EXTENSION=0x5000c500aaaa0001\n")
	got := map[string]Badge{}
	for _, b := range s.Badges() {
		got[b.Bay] = b
	}
	if len(got) != 3 {
		t.Fatalf("three disks in bays, not the one elsewhere: %+v", got)
	}
	a := got["DS 1"]
	if a.Serial != "AAA111" || a.ID != "wwn-0x5000c500aaaa0001" || !a.Confirmed || a.Enclosure != "DS2415+ main unit" || len(a.Help) != 7 {
		t.Fatalf("%+v", a)
	}
	// Without a udev record the serial the kernel kept is used.
	if got["DS 10"].Serial != "BBB222" || got["DX 4"].Serial != "CCC333" || got["DX 4"].Enclosure != "DX1215 expansion unit" {
		t.Fatalf("%+v", got)
	}

	file, lock := filepath.Join(f.root, "bays/x.json"), filepath.Join(f.root, "run/lock")
	if n, err := WriteBadges(file, lock, s.Badges); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if !strings.Contains(f.read("bays/x.json"), `"version":1`) {
		t.Fatal(f.read("bays/x.json"))
	}
	// A machine that is not known says nothing.
	f.put("sys/class/dmi/id/product_name", "Other\n")
	if n, err := WriteBadges(file, lock, s.Badges); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("an old file stays")
	}
}
