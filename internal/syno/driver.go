package syno

// The kernel driver synology_dx. The plugin carries one build per MOS kernel in
// Modules/<kernel release>/ and loads it with insmod. A kernel without a build
// gets no driver: nothing is loaded, nothing is written, the fans stay as the
// hardware runs them.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Module is the kernel module's name.
const Module = "synology_dx"

// Run runs a command and returns its output.
type Run func(ctx context.Context, name string, args ...string) (string, error)

// Loader loads and unloads the driver.
type Loader struct {
	Synology
	// Modules holds a folder per kernel release with synology_dx.ko in it.
	Modules string
	// Dir is in RAM; it records that this plugin loaded the driver.
	Dir           string
	Insmod, Rmmod string
	Run           Run
}

// Driver is its state, for the page.
type Driver struct {
	Kernel  string   `json:"kernel"`
	State   string   `json:"state"` // loaded, ready, no_build, no_kernel
	Version string   `json:"version"`
	Ours    bool     `json:"ours"` // loaded by this plugin, so it unloads it
	Builds  []string `json:"builds"`
	Message string   `json:"message"`
}

func (l Loader) loaded() bool {
	_, err := os.Stat(l.Host.Path("sys/module/" + Module))
	return err == nil
}

// module is the build for a kernel, or "" if there is none. The kernel name
// comes from outside, so it must name a folder of Modules and nothing else.
func (l Loader) module(kernel string) string {
	if kernel == "" || kernel != filepath.Base(kernel) || strings.HasPrefix(kernel, ".") {
		return ""
	}
	ko := filepath.Join(l.Modules, kernel, Module+".ko")
	if st, err := os.Stat(ko); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return ko
}

// Builds lists the kernels there is a driver for.
func (l Loader) Builds() []string {
	out := []string{}
	entries, _ := os.ReadDir(l.Modules) // no folder: no builds, which every caller says
	for _, e := range entries {
		if l.module(e.Name()) != "" {
			out = append(out, e.Name())
		}
	}
	return out
}

// mark tells one load of the module from another: the source it was built from
// and the sysfs folder, which is new at every load.
func (l Loader) mark() string {
	var st syscall.Stat_t
	if syscall.Stat(l.Host.Path("sys/module/"+Module), &st) != nil {
		return ""
	}
	return l.Host.Read("sys/module/"+Module+"/srcversion") + " " + strconv.FormatUint(st.Ino, 10)
}

func (l Loader) record() string { return filepath.Join(l.Dir, "loaded") }

func (l Loader) ours() bool {
	b, err := os.ReadFile(l.record())
	return err == nil && l.loaded() && string(b) == l.mark()
}

func (l Loader) noBuild(kernel string) string {
	have := strings.Join(l.Builds(), ", ")
	if have == "" {
		have = "none"
	}
	return fmt.Sprintf("This plugin has no %s driver for kernel %s (it has: %s), so none is loaded. The bay lights of the DS2415+ stay dark and the expansion unit's readings are missing. The fans run as the hardware runs them; this plugin never sets them. Update the plugin once it lists this kernel.", Module, kernel, have)
}

// State reads; it loads and writes nothing.
func (l Loader) State() Driver {
	d := Driver{Kernel: l.Host.Read("proc/sys/kernel/osrelease"), Builds: l.Builds()}
	switch {
	case l.loaded():
		d.State, d.Ours = "loaded", l.ours()
		d.Version = l.Host.Read("sys/module/" + Module + "/version")
		d.Message = "The driver is loaded."
		if !d.Ours {
			d.Message = "The driver is loaded, but not by this plugin (or the machine does not remember that it was). The plugin uses it and leaves it loaded when removed."
		}
	case d.Kernel == "":
		d.State, d.Message = "no_kernel", "The running kernel is not known (/proc/sys/kernel/osrelease), so no driver build is chosen."
	case l.module(d.Kernel) == "":
		d.State, d.Message = "no_build", l.noBuild(d.Kernel)
	case len(l.Hosts()) == 0:
		d.State, d.Message = "ready", "The driver is not loaded. It loads only with an expansion unit attached and switched on, so without one the DS2415+ bay lights are not driven."
	default:
		d.State, d.Message = "ready", "The driver is not loaded. Press Save under Settings to load it."
	}
	return d
}

func (l Loader) lock() (func(), error) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(l.Dir, "driver.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return func() { f.Close() }, nil
}

// Apply loads the driver on a known machine and sets the bay lights on or off.
// It returns what it did, in words.
func (l Loader) Apply(ctx context.Context, lights bool) (string, error) {
	model, ok := l.Model()
	if !ok {
		return "Nothing loaded. " + model.Source, nil
	}
	unlock, err := l.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if !l.loaded() {
		kernel := l.Host.Read("proc/sys/kernel/osrelease")
		ko := l.module(kernel)
		if ko == "" {
			return "", errors.New(l.noBuild(kernel))
		}
		hosts := l.Hosts()
		if len(hosts) == 0 {
			return "No expansion unit seen: " + Module + " does not load without one, so the DS2415+ bay lights are not driven. Switch the unit on and save again.", nil
		}
		addr, err := l.symbol("ata_exec_internal")
		if err != nil {
			return "", err
		}
		list := make([]string, len(hosts))
		for i, h := range hosts {
			list[i] = strconv.Itoa(h)
		}
		if out, err := l.Run(ctx, l.Insmod, ko, "hosts="+strings.Join(list, ","), "exec_internal="+addr, "ds_leds=1"); err != nil {
			return "", fmt.Errorf("the driver did not load (insmod: %w: %s). The kernel log (dmesg) says why. Fans are as before", err, strings.TrimSpace(out))
		}
		if err := os.WriteFile(l.record(), []byte(l.mark()), 0o644); err != nil {
			return "", fmt.Errorf("the driver is loaded, but that could not be recorded, so removing the plugin will leave it loaded: %w", err)
		}
	}
	word := map[bool]string{true: "on", false: "off"}[lights]
	if err := l.lights(lights); err != nil {
		return "", fmt.Errorf("the bay lights could not be switched %s: %w", word, err)
	}
	return "Driver loaded, bay lights " + word + ".", nil
}

// Unload removes the module if this plugin loaded it.
func (l Loader) Unload(ctx context.Context) (string, error) {
	unlock, err := l.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if !l.loaded() {
		return "The driver is not loaded.", nil
	}
	if !l.ours() {
		return "The driver was not loaded by this plugin, so it is left loaded.", nil
	}
	if out, err := l.Run(ctx, l.Rmmod, Module); err != nil {
		return "", fmt.Errorf("the driver could not be unloaded (rmmod: %w: %s); a restart removes it", err, strings.TrimSpace(out))
	}
	if err := os.Remove(l.record()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return "Driver unloaded.", nil
}

// symbol is the address of a kernel function, which the driver checks again.
func (s Synology) symbol(name string) (string, error) {
	b, err := os.ReadFile(s.Host.Path("proc/kallsyms"))
	if err != nil {
		return "", err
	}
	found := map[string]bool{}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) >= 3 && f[2] == name {
			found[f[0]] = true
		}
	}
	for a := range found {
		if n, err := strconv.ParseUint(a, 16, 64); len(found) == 1 && len(a) == 16 && err == nil && n != 0 {
			return "0x" + a, nil
		}
	}
	return "", fmt.Errorf("the address of %s is not readable from /proc/kallsyms: not loading", name)
}

// lights switches the bay lights of both units. A file that is not there is
// left out: the driver decides what a unit has.
func (s Synology) lights(on bool) error {
	ds, dx := "0", "0"
	if on {
		ds, dx = "1", "1"
	}
	files, _ := filepath.Glob(s.Host.Path(drv + "/ds/*/leds_enabled"))
	var failed []error
	for _, f := range files {
		rel := drv + "/ds/" + filepath.Base(filepath.Dir(f)) + "/leds_enabled"
		if s.Host.Read(rel) != ds {
			failed = append(failed, s.write(rel, ds))
		}
	}
	rel := unit + "/dx_leds_enabled"
	if v := s.Host.Read(rel); v != "" && v != dx {
		if err := s.write(rel, dx); !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

