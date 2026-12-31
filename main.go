// mos-synology-hardware reports a Synology DS2415+ (with a DX1215) as the server
// sees it, blinks a bay's light and loads the driver, for the plugin's page.
//
// usage: mos-synology-hardware status
//
//	mos-synology-hardware locate BAY [--seconds N] | locate stop
//	mos-synology-hardware driver apply | unload | has KERNEL
//	mos-synology-hardware bays [remove]
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"mos-synology-hardware/internal/syno"
)

// The places the program uses; tests point them elsewhere.
var (
	host   = syno.Host{Root: "/"}
	runDir = "/run/mos-synology-hardware"

	// Read by MOS's pages where they can show a bay beside a disk.
	bayFile = "/run/mos-disk-bays/synology-hardware.json"

	settings = "/boot/optional/plugins/synology-hardware/settings.json"
	modules  = "/usr/lib/mos-synology-hardware/modules"
	// MOS starts plugin programs with a short PATH.
	insmod = "/usr/sbin/insmod"
	rmmod  = "/usr/sbin/rmmod"
)

const usage = "usage: mos-synology-hardware status | locate BAY [--seconds N] | locate stop | driver apply | driver unload | driver has KERNEL | bays [remove]"

type options struct {
	BayLights     bool `json:"bay_lights"`
	LocateSeconds int  `json:"locate_seconds"`
}

// readOptions gives the saved settings over the defaults. A file that cannot be
// understood is an error, with the defaults.
func readOptions() (options, error) {
	def := options{BayLights: true, LocateSeconds: 30}
	o := def
	b, err := os.ReadFile(settings)
	if errors.Is(err, fs.ErrNotExist) {
		return def, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &o)
	}
	if err != nil {
		return def, fmt.Errorf("the saved settings (%s) cannot be read, so the defaults apply (bay lights on, 30 seconds): %w", settings, err)
	}
	if o.LocateSeconds < 1 || o.LocateSeconds > int(syno.MaxLocate/time.Second) {
		o.LocateSeconds = def.LocateSeconds
	}
	return o, nil
}

func command(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

func loader() syno.Loader {
	return syno.Loader{Synology: syno.Synology{Host: host}, Modules: modules, Dir: runDir, Insmod: insmod, Rmmod: rmmod, Run: command}
}

func locator() syno.Locator {
	return syno.Locator{Dir: runDir, Lamp: syno.Synology{Host: host}, Now: time.Now, Tick: func(ctx context.Context, d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}}
}

// writeBays says which bay each disk is in, for MOS's own pages. A machine that
// is not known gets no file.
func writeBays() (int, error) {
	return syno.WriteBadges(bayFile, filepath.Join(runDir, "bays.lock"), syno.Synology{Host: host}.Badges)
}

func bayProblem(err error) string {
	return "The bays beside the disks on MOS's own pages could not be written (" + bayFile + "): " + err.Error()
}

type message struct {
	Message string `json:"message"`
}

type status struct {
	syno.Report
	Driver *syno.Driver `json:"driver"` // null on a machine that is not known
}

func report() status {
	l, loc := loader(), locator()
	// Looking also puts out a light whose time is over.
	active, err := loc.Active(false)
	r := status{Report: l.Report()}
	if err != nil {
		r.Notes = append(r.Notes, "A locate light could not be put out: "+err.Error())
	}
	for u := range r.Units {
		for b := range r.Units[u].Bays {
			r.Units[u].Bays[b].Locating = active[r.Units[u].Bays[b].ID]
		}
	}
	if r.Supported {
		d := l.State()
		r.Driver = &d
	}
	return r
}

func locate(id string, seconds int) (any, error) {
	l := locator()
	token, err := l.Start(id, seconds)
	if err != nil {
		return nil, err
	}
	// The runner outlives this command and the request that started it.
	self, err := os.Executable()
	if err == nil {
		child := exec.Command(self, "locate-run", id, token)
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err = child.Start(); err == nil {
			err = child.Process.Release()
		}
	}
	if err != nil {
		_, off := l.Active(true)
		return nil, errors.Join(err, off)
	}
	return message{fmt.Sprintf("Bay %s blinks for %d s.", id, seconds)}, nil
}

func dispatch(ctx context.Context, args []string) (any, error) {
	switch {
	case len(args) == 1 && args[0] == "status":
		r := report()
		if _, err := readOptions(); err != nil {
			r.Notes = append(r.Notes, err.Error())
		}
		if _, err := writeBays(); err != nil {
			r.Notes = append(r.Notes, bayProblem(err))
		}
		return r, nil
	case len(args) == 2 && args[0] == "locate" && args[1] == "stop":
		_, err := locator().Active(true)
		return message{"Locate lights are out."}, err
	case len(args) == 2 && args[0] == "locate":
		o, err := readOptions()
		if err != nil {
			return nil, err
		}
		return locate(args[1], o.LocateSeconds)
	case len(args) == 4 && args[0] == "locate" && args[2] == "--seconds":
		n, err := strconv.Atoi(args[3])
		if err != nil {
			return nil, errors.New(usage)
		}
		return locate(args[1], n)
	case len(args) == 3 && args[0] == "locate-run":
		return nil, locator().Run(ctx, args[1], args[2])
	case len(args) == 2 && args[0] == "driver" && args[1] == "apply":
		// An unreadable file means the defaults; status says so on the page.
		o, _ := readOptions()
		m, err := loader().Apply(ctx, o.BayLights)
		// The expansion unit's bays are known once the driver names the unit.
		if _, w := writeBays(); w != nil {
			fmt.Fprintln(os.Stderr, bayProblem(w))
		}
		return message{m}, err
	case len(args) == 2 && args[0] == "driver" && args[1] == "unload":
		_, off := locator().Active(true)
		m, err := loader().Unload(ctx)
		if _, w := writeBays(); w != nil {
			fmt.Fprintln(os.Stderr, bayProblem(w))
		}
		return message{m}, errors.Join(off, err)
	case len(args) == 3 && args[0] == "driver" && args[1] == "has":
		l := loader()
		if _, ok := l.Model(); !ok {
			return message{"Not a machine this plugin drives, so no driver is needed."}, nil
		}
		for _, k := range l.Builds() {
			if k == args[2] {
				return message{"There is a driver for kernel " + k + "."}, nil
			}
		}
		return nil, fmt.Errorf("no driver for kernel %q in this version of the plugin", args[2])
	case len(args) == 1 && args[0] == "bays":
		n, err := writeBays()
		return map[string]int{"disks": n}, err
	case len(args) == 2 && args[0] == "bays" && args[1] == "remove":
		return map[string]int{"disks": 0}, syno.RemoveBadges(bayFile)
	}
	return nil, errors.New(usage)
}

func run(args []string, out, errOut io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	v, err := dispatch(ctx, args)
	if err == nil && v != nil {
		err = json.NewEncoder(out).Encode(v)
	}
	if err != nil {
		// MOS hands the page what is on stderr when a command fails.
		if e := json.NewEncoder(errOut).Encode(map[string]string{"error": err.Error()}); e != nil {
			fmt.Fprintln(errOut, err)
		}
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
