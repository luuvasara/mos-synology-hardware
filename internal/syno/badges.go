package syno

// The file that tells MOS's own pages which bay a drive is in:
// /run/mos-disk-bays/<plugin>.json, replaced as a whole by rename. A MOS that
// does not read it is not disturbed by it.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Badge is one drive with its bay.
type Badge struct {
	Serial    string            `json:"serial,omitempty"`
	ID        string            `json:"id,omitempty"` // a name in /dev/disk/by-id
	Bay       string            `json:"bay"`
	Enclosure string            `json:"enclosure"`
	Confirmed bool              `json:"confirmed"`
	Help      map[string]string `json:"help"`
}

type badgeFile struct {
	Version int     `json:"version"`
	Disks   []Badge `json:"disks"`
}

var wwnName = regexp.MustCompile(`^0x[0-9a-f]+$`)

// identity is the serial as lsblk gives it, which is how MOS knows a drive, and
// its WWN name. Both come from what udev and the kernel kept: no command goes to
// the drive.
func (h Host) identity(dev string) (serial, id string) {
	props := map[string]string{}
	for line := range strings.SplitSeq(h.Read("run/udev/data/b"+h.Read("sys/block/"+dev+"/dev")), "\n") {
		if k, v, ok := strings.Cut(strings.TrimPrefix(line, "E:"), "="); ok && strings.HasPrefix(line, "E:") {
			props[k] = v
		}
	}
	for _, k := range []string{"ID_SCSI_SERIAL", "ID_SERIAL_SHORT", "ID_SERIAL"} {
		if serial = props[k]; serial != "" {
			break
		}
	}
	// VPD page 0x80: four bytes of header, the last of them the length.
	if b, err := os.ReadFile(h.Path("sys/block/" + dev + "/device/vpd_pg80")); serial == "" && err == nil && len(b) > 4 {
		serial = strings.TrimSpace(strings.Trim(string(b[4:min(4+int(b[3]), len(b))]), "\x00"))
	}
	if w := props["ID_WWN_WITH_EXTENSION"]; wwnName.MatchString(w) {
		id = "wwn-" + w
	}
	return serial, id
}

// WriteBadges replaces the file, or removes it when there is nothing to say.
// Only one writer at a time, and the drives are listed while it holds the lock:
// the last one to write has seen the latest state.
func WriteBadges(file, lock string, list func() []Badge) (n int, err error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return 0, err
	}
	l, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return 0, err
	}
	defer l.Close() // closing releases the lock
	if err := syscall.Flock(int(l.Fd()), syscall.LOCK_EX); err != nil {
		return 0, err
	}
	all := []Badge{}
	for _, b := range list() {
		if b.Serial != "" || b.ID != "" {
			all = append(all, b)
		}
	}
	if len(all) == 0 {
		return 0, RemoveBadges(file)
	}
	data, err := json.Marshal(badgeFile{1, all})
	if err != nil {
		return 0, err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	f, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return 0, err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Chmod(0o644), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		return 0, errors.Join(err, os.Remove(f.Name()))
	}
	return len(all), nil
}

// RemoveBadges takes the file away; that it is not there is fine.
func RemoveBadges(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
