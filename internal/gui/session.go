// Package gui is a local web interface for the configurator: an HTTP API on
// the loopback interface plus the embedded page that uses it.
package gui

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"xbelite2-configurator/internal/device"
	"xbelite2-configurator/internal/protocol"
)

// Connection states reported to the page.
const (
	StatusReady     = "ready"
	StatusUnplugged = "unplugged"
	StatusNoAccess  = "noaccess"
	StatusError     = "error"
)

// Profile is the editable part of one controller profile. Button slices are in
// protocol.Inputs order. Codes are ints because []byte would become base64.
type Profile struct {
	ID        int       `json:"id"`
	Normal    []int     `json:"normal"`
	Shift     []int     `json:"shift"`
	Color     string    `json:"color"` // "#rrggbb", or "" for the default color
	Vibration Vibration `json:"vibration"`
}

// Vibration holds the motor strengths in percent.
type Vibration struct {
	LeftGrip     int `json:"leftGrip"`
	RightGrip    int `json:"rightGrip"`
	LeftTrigger  int `json:"leftTrigger"`
	RightTrigger int `json:"rightTrigger"`
}

// State is what the page shows.
type State struct {
	Status   string    `json:"status"`
	Error    string    `json:"error,omitempty"`
	Demo     bool      `json:"demo"`
	Profiles []Profile `json:"profiles,omitempty"`
}

var (
	errNotConnected = errors.New("Der Controller ist nicht verbunden.")
	errBadInput     = errors.New("ungültige Eingabe")
)

// Platform finds the controller and opens it.
type Platform struct {
	// Find returns an ID that changes when the controller is plugged in again
	// ("" when there is none) and whether this user may write to it.
	Find func() (id string, writable bool)
	Open func() (device.Controller, error)
}

// Session owns the connection to the controller.
type Session struct {
	plat    Platform
	backups *Backups
	demo    bool

	op sync.Mutex // serializes everything that opens, reads or writes the controller

	mu     sync.Mutex // guards dev, id and closed
	dev    device.Controller
	id     string
	closed bool

	// Held for reading while previews and rumble use dev without op, so that
	// drop cannot free the USB handle under them.
	inUse sync.RWMutex

	ledMu      sync.Mutex
	previewing bool

	rumbleMu    sync.Mutex
	rumbleTimer *time.Timer
	rumbleGen   int
}

func NewSession(plat Platform, backups *Backups, demo bool) *Session {
	return &Session{plat: plat, backups: backups, demo: demo}
}

func (s *Session) current() device.Controller {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dev
}

// use runs f on the connected controller and keeps it open meanwhile.
func (s *Session) use(f func(device.Controller) error) error {
	s.inUse.RLock()
	defer s.inUse.RUnlock()
	dev := s.current()
	if dev == nil {
		return errNotConnected
	}
	return f(dev)
}

func (s *Session) drop() {
	s.inUse.Lock()
	defer s.inUse.Unlock()
	s.mu.Lock()
	dev := s.dev
	s.dev, s.id = nil, ""
	s.mu.Unlock()
	if dev != nil {
		dev.Close()
	}
}

// State connects if needed and reads all profiles.
func (s *Session) State() State {
	s.op.Lock()
	defer s.op.Unlock()
	st := State{Demo: s.demo}
	id, writable := s.plat.Find()
	s.mu.Lock()
	stale, closed := s.dev != nil && s.id != id, s.closed
	s.mu.Unlock()
	if closed {
		st.Status = StatusUnplugged
		return st
	}
	if stale {
		s.drop()
	}
	if id == "" {
		st.Status = StatusUnplugged
		return st
	}
	if s.current() == nil {
		if !writable {
			st.Status = StatusNoAccess
			return st
		}
		dev, err := s.plat.Open()
		if err != nil {
			st.Status, st.Error = StatusError, err.Error()
			return st
		}
		s.mu.Lock()
		s.dev, s.id = dev, id
		s.mu.Unlock()
	}
	for _, p := range protocol.Profiles {
		pages, err := readPages(s.current(), p)
		if err == nil {
			var prof Profile
			if prof, err = decode(p, pages); err == nil {
				st.Profiles = append(st.Profiles, prof)
				continue
			}
		}
		s.drop()
		return State{Demo: s.demo, Status: StatusError, Error: err.Error()}
	}
	st.Status = StatusReady
	return st
}

// Live is what the controller is doing right now.
type Live struct {
	Connected bool     `json:"connected"`
	Pressed   []string `json:"pressed"`
	// Sticks run from -1 to 1 (right and up are positive), triggers from 0 to 1.
	LX float64 `json:"lx"`
	LY float64 `json:"ly"`
	RX float64 `json:"rx"`
	RY float64 `json:"ry"`
	LT float64 `json:"lt"`
	RT float64 `json:"rt"`
}

// Live reports whether the controller is still there, what is held down, and
// where the sticks and triggers are.
func (s *Session) Live() Live {
	id, _ := s.plat.Find()
	s.mu.Lock()
	dev, same := s.dev, s.id == id
	s.mu.Unlock()
	if dev == nil || !same {
		return Live{}
	}
	a := dev.Axes()
	stick := func(v int16) float64 { return max(float64(v)/32767, -1) }
	trigger := func(v uint16) float64 { return min(float64(v)/1023, 1) }
	return Live{Connected: true, Pressed: dev.Pressed(),
		LX: stick(a.LX), LY: stick(a.LY), RX: stick(a.RX), RY: stick(a.RY),
		LT: trigger(a.LT), RT: trigger(a.RT)}
}

// Save backs the stored profile up, applies want to it and writes it.
// Bytes the page does not know about are written back unchanged.
func (s *Session) Save(want Profile) (Profile, error) {
	return s.write(want.ID, func(pages map[byte][]byte) error { return apply(pages, want) })
}

// Restore writes a backup to the profile it came from, after backing up what
// is there now.
func (s *Session) Restore(backupID string) (Profile, error) {
	b, err := s.backups.Load(backupID)
	if err != nil {
		return Profile{}, err
	}
	return s.write(b.Profile, func(pages map[byte][]byte) error {
		for page := range pages {
			pages[page] = slices.Clone(b.pages[page])
		}
		return nil
	})
}

func (s *Session) write(profile int, edit func(map[byte][]byte) error) (Profile, error) {
	if !slices.Contains(protocol.Profiles, profile) {
		return Profile{}, fmt.Errorf("%w: Profil %d", errBadInput, profile)
	}
	s.op.Lock()
	defer s.op.Unlock()
	dev := s.current()
	if dev == nil {
		return Profile{}, errNotConnected
	}
	pages, err := readPages(dev, profile)
	if err != nil {
		return Profile{}, err
	}
	before := clonePages(pages)
	if err := edit(pages); err != nil {
		return Profile{}, err
	}
	if err := s.backups.Save(profile, before); err != nil {
		return Profile{}, fmt.Errorf("Backup fehlgeschlagen, nichts wurde geändert: %w", err)
	}
	if err := dev.WriteProfile(profile, pages); err != nil {
		// Some pages may be new and some old: put the previous state back, and
		// reconnect so the page shows what is really stored.
		undo := dev.WriteProfile(profile, before)
		s.drop()
		if undo != nil {
			return Profile{}, fmt.Errorf("Schreiben fehlgeschlagen. Profil %d kann unvollständig sein, bitte den letzten Stand aus den Backups laden: %w", profile, err)
		}
		return Profile{}, fmt.Errorf("Schreiben fehlgeschlagen, der vorherige Stand wurde wiederhergestellt: %w", err)
	}
	if pages, err = readPages(dev, profile); err != nil {
		return Profile{}, err
	}
	s.EndPreview()
	return decode(profile, pages)
}

// Preview shows a color on the controller without storing it.
func (s *Session) Preview(color string) error {
	rgb, err := parseColor(color)
	if err != nil {
		return err
	}
	s.ledMu.Lock()
	defer s.ledMu.Unlock()
	s.previewing = true
	return s.use(func(dev device.Controller) error { return dev.PreviewLED(rgb) })
}

// EndPreview returns the light to the stored color if a preview is showing.
func (s *Session) EndPreview() error {
	s.ledMu.Lock()
	defer s.ledMu.Unlock()
	if !s.previewing {
		return nil
	}
	s.previewing = false
	return s.use(device.Controller.EndPreview)
}

const rumbleFor = 600 * time.Millisecond

// Rumble buzzes all motors briefly; the controller scales them by the
// strengths stored in its active profile.
func (s *Session) Rumble() error {
	s.rumbleMu.Lock()
	defer s.rumbleMu.Unlock()
	if s.rumbleTimer != nil {
		s.rumbleTimer.Stop()
	}
	s.rumbleGen++
	gen := s.rumbleGen
	// Armed even if the send fails: it may have reached the controller.
	s.rumbleTimer = time.AfterFunc(rumbleFor, func() {
		s.rumbleMu.Lock()
		defer s.rumbleMu.Unlock()
		if gen == s.rumbleGen { // not superseded by a later test
			s.stopRumbleLocked()
		}
	})
	return s.use(func(dev device.Controller) error {
		return dev.Rumble(protocol.Motors{LeftGrip: 100, RightGrip: 100, LeftTrigger: 100, RightTrigger: 100})
	})
}

func (s *Session) stopRumbleLocked() {
	if s.rumbleTimer == nil {
		return
	}
	s.rumbleTimer.Stop()
	s.rumbleTimer = nil
	off := func(dev device.Controller) error { return dev.Rumble(protocol.Motors{}) }
	if s.use(off) != nil {
		_ = s.use(off)
	}
}

// Close waits for a running write, then hands the controller back to the OS.
func (s *Session) Close() {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	s.closed = true // a request still waiting must not reopen the controller
	s.mu.Unlock()
	s.rumbleMu.Lock()
	s.stopRumbleLocked()
	s.rumbleMu.Unlock()
	_ = s.EndPreview()
	s.drop()
}

// --- pages <-> Profile -------------------------------------------------------

func readPages(dev device.Controller, profile int) (map[byte][]byte, error) {
	pages := map[byte][]byte{}
	for _, page := range protocol.PageIDs(profile).WriteOrder() {
		d, err := dev.ReadPage(page)
		if err != nil {
			return nil, err
		}
		if len(d) != protocol.PageSize(page) {
			return nil, fmt.Errorf("page 0x%02x has %d bytes, want %d", page, len(d), protocol.PageSize(page))
		}
		pages[page] = d
	}
	return pages, nil
}

func clonePages(pages map[byte][]byte) map[byte][]byte {
	out := map[byte][]byte{}
	for k, v := range pages {
		out[k] = slices.Clone(v)
	}
	return out
}

func decode(profile int, pages map[byte][]byte) (Profile, error) {
	ids := protocol.PageIDs(profile)
	normal, err := protocol.ParseMappingPage(pages[ids.MapStandard])
	if err != nil {
		return Profile{}, err
	}
	shift, err := protocol.ParseMappingPage(pages[ids.MapShift])
	if err != nil {
		return Profile{}, err
	}
	p := Profile{ID: profile, Normal: buttons(&normal), Shift: buttons(&shift), Vibration: vibration(&normal)}
	if rgb, custom := normal.Color(); custom {
		p.Color = fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
	}
	return p, nil
}

func buttons(m *protocol.MappingPage) []int {
	out := make([]int, len(protocol.Inputs))
	for i, in := range protocol.Inputs {
		out[i] = int(m[in.Offset])
	}
	return out
}

// vibration caps at 100: Xbox Accessories stores 0xff for "full" at times.
func vibration(m *protocol.MappingPage) Vibration {
	v := m.Vibration()
	pct := func(b byte) int { return min(int(b), 100) }
	return Vibration{pct(v.LeftGrip), pct(v.RightGrip), pct(v.LeftTrigger), pct(v.RightTrigger)}
}

// apply edits the profile's mapping pages in place. Only values that differ
// from what is stored are touched.
func apply(pages map[byte][]byte, want Profile) error {
	have, err := decode(want.ID, pages)
	if err != nil {
		return err
	}
	var rgb [3]byte
	if want.Color != "" {
		if rgb, err = parseColor(want.Color); err != nil {
			return err
		}
	}
	v := want.Vibration
	for _, pct := range []int{v.LeftGrip, v.RightGrip, v.LeftTrigger, v.RightTrigger} {
		if pct < 0 || pct > 100 {
			return fmt.Errorf("%w: Vibration %d", errBadInput, pct)
		}
	}
	ids := protocol.PageIDs(want.ID)
	for _, e := range []struct {
		page       byte
		have, want []int
	}{{ids.MapStandard, have.Normal, want.Normal}, {ids.MapShift, have.Shift, want.Shift}} {
		if len(e.want) != len(protocol.Inputs) {
			return fmt.Errorf("%w: %d Tasten", errBadInput, len(e.want))
		}
		m, err := protocol.ParseMappingPage(pages[e.page])
		if err != nil {
			return err
		}
		for i, code := range e.want {
			if code == e.have[i] {
				continue // also keeps codes this program does not know
			}
			if code < 0 || code > 0xFF || !slices.Contains(protocol.OutputOrder, byte(code)) {
				return fmt.Errorf("%w: Ziel %d", errBadInput, code)
			}
			m[protocol.Inputs[i].Offset] = byte(code)
		}
		if want.Color != have.Color {
			m.SetColor(rgb, want.Color != "")
		}
		if v != have.Vibration {
			m.SetVibration(protocol.Motors{LeftGrip: byte(v.LeftGrip), RightGrip: byte(v.RightGrip),
				LeftTrigger: byte(v.LeftTrigger), RightTrigger: byte(v.RightTrigger)})
		}
		pages[e.page] = m[:]
	}
	return nil
}

func parseColor(s string) (rgb [3]byte, err error) {
	b, err := hex.DecodeString(strings.TrimPrefix(s, "#"))
	if err != nil || len(s) != 7 || len(b) != 3 {
		return rgb, fmt.Errorf("%w: Farbe %q", errBadInput, s)
	}
	return [3]byte(b), nil
}
