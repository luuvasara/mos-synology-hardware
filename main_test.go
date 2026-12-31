package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// point aims the program at a made-up machine.
func point(t *testing.T) string {
	root := t.TempDir()
	host.Root, runDir, modules = root, filepath.Join(root, "run"), filepath.Join(root, "modules")
	settings = filepath.Join(root, "settings.json")
	bayFile = filepath.Join(root, "bays/synology-hardware.json")
	return root
}

func put(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
		t.Fatal(err)
	}
}

func call(args ...string) (string, string, int) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestSettings(t *testing.T) {
	point(t)
	if o, err := readOptions(); err != nil || !o.BayLights || o.LocateSeconds != 30 {
		t.Errorf("no file: %+v %v", o, err)
	}
	put(t, settings, `{"bay_lights":false}`)
	if o, err := readOptions(); err != nil || o.BayLights || o.LocateSeconds != 30 {
		t.Errorf("part of the settings: %+v %v", o, err)
	}
	put(t, settings, `{"locate_seconds":9999}`)
	if o, err := readOptions(); err != nil || !o.BayLights || o.LocateSeconds != 30 {
		t.Errorf("out of range: %+v %v", o, err)
	}
	put(t, settings, `{`)
	o, err := readOptions()
	if err == nil || !o.BayLights {
		t.Errorf("broken file: %+v %v", o, err)
	}
	out, _, code := call("status")
	if code != 0 || !strings.Contains(out, "cannot be read, so the defaults apply") {
		t.Error(code, out)
	}
}

func TestOtherMachine(t *testing.T) {
	root := point(t)
	put(t, filepath.Join(root, "sys/class/dmi/id/sys_vendor"), "Dell\n")
	put(t, filepath.Join(root, "sys/class/dmi/id/product_name"), "Box\n")
	out, _, code := call("status")
	var s status
	if err := json.Unmarshal([]byte(out), &s); err != nil || code != 0 || s.Supported || s.Driver != nil || !strings.Contains(s.Model.Source, `"Dell" "Box"`) {
		t.Fatal(code, out, err)
	}
	if out, _, code = call("driver", "apply"); code != 0 || !strings.Contains(out, "Nothing loaded") {
		t.Error(code, out)
	}
	if out, _, code = call("driver", "has", "9.9.9"); code != 0 || !strings.Contains(out, "no driver is needed") {
		t.Error(code, out)
	}
	if _, e, code := call("locate", "main:1", "--seconds", "5"); code != 1 || !strings.Contains(e, "not a known Synology model") {
		t.Error(code, e)
	}
}

// Errors go to stderr: MOS drops stdout when a command fails.
func TestErrorsOnStderr(t *testing.T) {
	point(t)
	for _, args := range [][]string{nil, {"nonsense"}, {"locate", "main:1", "--seconds", "x"}, {"driver", "load"}} {
		out, e, code := call(args...)
		if code != 1 || out != "" || !strings.Contains(e, `"error"`) {
			t.Error(args, code, out, e)
		}
	}
}
