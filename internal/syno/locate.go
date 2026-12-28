package syno

// Locate: the orange light of one bay blinks for a while. Nothing here touches
// a disk, so a sleeping disk stays asleep.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Lamp drives the locate light of one bay.
type Lamp interface {
	// Lamp prepares the light of a bay. set(true) and set(false) switch it,
	// off puts back what was there. blink is how often set must alternate for
	// the light to blink; 0 means the hardware blinks by itself.
	Lamp(bayID string) (set func(on bool) error, blink time.Duration, err error)
}

// MaxLocate bounds how long a light can be asked to blink.
const MaxLocate = 300 * time.Second

var bayID = regexp.MustCompile(`^[a-z]+:[0-9]{1,3}$`)

// Locator keeps one file per blinking bay in Dir (RAM): "deadline token".
// The file is the truth: a runner that no longer finds its token stops, and a
// file past its deadline is cleared by whoever sees it first.
type Locator struct {
	Dir  string
	Lamp Lamp
	Now  func() time.Time
	// Tick waits; the tests replace it.
	Tick func(ctx context.Context, d time.Duration)
}

func (l Locator) file(id string) string {
	return filepath.Join(l.Dir, "locate-"+strings.ReplaceAll(id, ":", "-"))
}

func (l Locator) read(id string) (deadline time.Time, token string, ok bool) {
	b, err := os.ReadFile(l.file(id))
	if err != nil {
		return
	}
	d, token, ok := strings.Cut(strings.TrimSpace(string(b)), " ")
	n, err := strconv.ParseInt(d, 10, 64)
	return time.Unix(n, 0), token, ok && err == nil
}

func (l Locator) lock() (func(), error) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(l.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Start lights a bay and records until when. The returned token is what Run
// needs; the caller must start Run, which is what ends the blinking.
func (l Locator) Start(id string, seconds int) (string, error) {
	d := time.Duration(seconds) * time.Second
	if !bayID.MatchString(id) {
		return "", fmt.Errorf("%q is not a bay (ex. main:3)", id)
	}
	if d < time.Second || d > MaxLocate {
		return "", fmt.Errorf("seconds must be 1 to %d", int(MaxLocate.Seconds()))
	}
	unlock, err := l.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	set, _, err := l.Lamp.Lamp(id)
	if err != nil {
		return "", err
	}
	token := strconv.FormatInt(l.Now().UnixNano(), 36)
	// The record comes first, so a light that is on can always be found again.
	if err := os.WriteFile(l.file(id), fmt.Appendf(nil, "%d %s\n", l.Now().Add(d).Unix(), token), 0o644); err != nil {
		return "", err
	}
	if err := set(true); err != nil {
		os.Remove(l.file(id))
		return "", err
	}
	return token, nil
}

// Run blinks until the deadline, the end of ctx, or another Start or Stop, and
// puts the light out unless a newer Start took the bay over.
func (l Locator) Run(ctx context.Context, id, token string) error {
	set, blink, err := l.Lamp.Lamp(id)
	if err != nil {
		return err
	}
	step := blink
	if step == 0 {
		step = time.Second
	}
	for on := true; ctx.Err() == nil; {
		deadline, have, ok := l.read(id)
		if !ok || have != token || !l.Now().Before(deadline) {
			break
		}
		l.Tick(ctx, step)
		if blink > 0 {
			unlock, err := l.lock()
			if err != nil {
				return err
			}
			if _, have, ok := l.read(id); ok && have == token {
				on = !on
				err = set(on)
			}
			unlock()
			if err != nil {
				break
			}
		}
	}
	unlock, err := l.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if _, have, ok := l.read(id); ok && have != token {
		return nil
	}
	return l.clear(id, set)
}

func (l Locator) clear(id string, set func(bool) error) error {
	err := set(false)
	if err == nil {
		err = os.Remove(l.file(id))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	}
	return err
}

// Active lists the bays with a record, and puts out any whose time is over (the
// runner died). all puts out every one.
func (l Locator) Active(all bool) (map[string]bool, error) {
	out := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(l.Dir, "locate-*"))
	if len(files) == 0 {
		return out, nil
	}
	unlock, err := l.lock()
	if err != nil {
		return out, err
	}
	defer unlock()
	var failed []error
	for _, f := range files {
		id := strings.Replace(strings.TrimPrefix(filepath.Base(f), "locate-"), "-", ":", 1)
		deadline, _, ok := l.read(id)
		if !all && ok && l.Now().Before(deadline) {
			out[id] = true
			continue
		}
		set, _, err := l.Lamp.Lamp(id)
		if err == nil {
			err = l.clear(id, set)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", id, err))
		}
	}
	return out, errors.Join(failed...)
}
