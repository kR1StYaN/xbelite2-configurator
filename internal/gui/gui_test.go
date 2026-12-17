package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"xbelite2-configurator/internal/device"
	"xbelite2-configurator/internal/fixture"
	"xbelite2-configurator/internal/protocol"
)

func newSession(t *testing.T) (*Session, *device.Fake) {
	t.Helper()
	fake := device.NewFake(fixture.Pages())
	s := NewSession(Platform{
		Find: func() (string, bool) { return "x", true },
		Open: func() (device.Controller, error) { return fake, nil },
	}, &Backups{Dir: t.TempDir()}, false)
	if st := s.State(); st.Status != StatusReady || len(st.Profiles) != 3 {
		t.Fatalf("state = %+v", st)
	}
	return s, fake
}

func profile(t *testing.T, s *Session, n int) Profile {
	t.Helper()
	return s.State().Profiles[n-1]
}

// The requested layout: upper paddles = d-pad left/right, lower = up/down.
func TestSaveChangesOnlyTheMappedBytes(t *testing.T) {
	s, fake := newSession(t)
	p := profile(t, s, 1)
	copy(p.Normal, []int{0x0B, 0x09, 0x0A, 0x08}) // P1 UR, P2 LR, P3 UL, P4 LL
	got, err := s.Save(p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Normal, p.Normal) {
		t.Errorf("normal = %v", got.Normal)
	}
	want := fixture.Pages()
	copy(want[0x20][1:5], []byte{0x0B, 0x09, 0x0A, 0x08})
	if !maps.EqualFunc(fake.Pages, want, bytes.Equal) {
		t.Errorf("pages differ from expected:\n%x\n%x", fake.Pages, want)
	}
	if order := []byte{fake.Writes[0][0][0], fake.Writes[1][0][0], fake.Writes[2][0][0], fake.Writes[3][0][0]}; !bytes.Equal(order, []byte{0x20, 0x26, 0x21, 0x27}) {
		t.Errorf("write order = %x", order)
	}
}

func TestUnknownValuesSurviveASave(t *testing.T) {
	s, fake := newSession(t)
	fake.Pages[0x20][1] = 0x42  // an output this program has no name for
	fake.Pages[0x20][28] = 0xFF // "full" as Xbox Accessories writes it
	p := profile(t, s, 1)
	if p.Vibration.RightGrip != 100 {
		t.Errorf("vibration = %+v", p.Vibration)
	}
	p.Normal[4] = 0x05 // A -> B
	if _, err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	if pg := fake.Pages[0x20]; pg[1] != 0x42 || pg[28] != 0xFF || pg[5] != 0x05 {
		t.Errorf("page = %x", pg)
	}
}

func TestColorAndVibrationGoToBothPages(t *testing.T) {
	s, fake := newSession(t)
	p := profile(t, s, 2)
	p.Color = "#0a0B0c"
	p.Vibration = Vibration{LeftGrip: 1, RightGrip: 2, LeftTrigger: 3, RightTrigger: 4}
	if _, err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	for _, page := range []byte{0x22, 0x28} {
		if got := fake.Pages[page]; !bytes.Equal(got[45:49], []byte{0, 10, 11, 12}) || !bytes.Equal(got[28:32], []byte{2, 1, 4, 3}) {
			t.Errorf("page %x = %x", page, got)
		}
	}
	p.Color = ""
	if got, err := s.Save(p); err != nil || got.Color != "" || fake.Pages[0x22][45] != 0xFF {
		t.Errorf("default color not restored: %+v %v", got, err)
	}
}

func TestBadInputWritesNothing(t *testing.T) {
	s, fake := newSession(t)
	for name, edit := range map[string]func(*Profile){
		"target":    func(p *Profile) { p.Normal[0] = 0x55 },
		"overflow":  func(p *Profile) { p.Normal[0] = 0x104 },
		"length":    func(p *Profile) { p.Shift = p.Shift[:3] },
		"color":     func(p *Profile) { p.Color = "#12345g" },
		"vibration": func(p *Profile) { p.Vibration.LeftGrip = 101 },
		"profile":   func(p *Profile) { p.ID = 4 },
	} {
		p := profile(t, s, 1)
		edit(&p)
		if _, err := s.Save(p); !errors.Is(err, errBadInput) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(fake.Writes) != 0 {
		t.Errorf("wrote %d pages", len(fake.Writes))
	}
	if l, _ := s.backups.List(); len(l) != 0 {
		t.Errorf("%d backups", len(l))
	}
}

func TestBackupAndRestore(t *testing.T) {
	s, fake := newSession(t)
	p := profile(t, s, 1)
	p.Normal[0] = 0
	if _, err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	l, err := s.backups.List()
	if err != nil || len(l) != 1 || l[0].Profile != 1 {
		t.Fatalf("backups = %+v, %v", l, err)
	}
	if _, err := s.Restore(l[0].ID); err != nil {
		t.Fatal(err)
	}
	if !maps.EqualFunc(fake.Pages, fixture.Pages(), bytes.Equal) {
		t.Error("restore did not bring back the original pages")
	}
	if l, _ := s.backups.List(); len(l) != 2 {
		t.Errorf("restore should back up first, have %d", len(l))
	}
}

func TestDamagedOrForeignBackupIsRefused(t *testing.T) {
	s, fake := newSession(t)
	id := "20260101-000000-000-p1"
	if err := os.WriteFile(filepath.Join(s.backups.Dir, id+".json"), []byte(`{"profile":1,"pages":{"20":"11"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{id, "../../etc/passwd", ""} {
		if _, err := s.Restore(bad); err == nil {
			t.Errorf("restored %q", bad)
		}
	}
	if len(fake.Writes) != 0 {
		t.Error("wrote to the controller")
	}
}

func TestNoBackupNoWrite(t *testing.T) {
	s, fake := newSession(t)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.backups.Dir = filepath.Join(file, "sub")
	p := profile(t, s, 1)
	p.Normal[0] = 0
	if _, err := s.Save(p); err == nil || len(fake.Writes) != 0 {
		t.Errorf("err = %v, writes = %d", err, len(fake.Writes))
	}
}

func TestConnectionStates(t *testing.T) {
	id, writable, opens := "", false, 0
	var openErr error
	s := NewSession(Platform{
		Find: func() (string, bool) { return id, writable },
		Open: func() (device.Controller, error) {
			opens++
			return device.NewFake(fixture.Pages()), openErr
		},
	}, &Backups{Dir: t.TempDir()}, false)
	check := func(want string, wantOpens int) {
		t.Helper()
		if st := s.State(); st.Status != want || opens != wantOpens {
			t.Errorf("status %q after %d opens, want %q after %d", st.Status, opens, want, wantOpens)
		}
	}
	check(StatusUnplugged, 0)
	id = "a"
	check(StatusNoAccess, 0)
	writable, openErr = true, errors.New("busy")
	check(StatusError, 1)
	openErr = nil
	check(StatusReady, 2)
	check(StatusReady, 2) // stays open
	id = "b"              // plugged in again
	if s.Live().Connected {
		t.Error("live should notice the replug")
	}
	check(StatusReady, 3)
	id = ""
	check(StatusUnplugged, 3)
	if _, err := s.Save(Profile{ID: 1}); !errors.Is(err, errNotConnected) {
		t.Errorf("save while unplugged: %v", err)
	}
}

func TestFindUSB(t *testing.T) {
	sys, dev := t.TempDir(), t.TempDir()
	put := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add := func(name, pid, num string) {
		for k, v := range map[string]string{"idVendor": "045e\n", "idProduct": pid + "\n", "busnum": "3\n", "devnum": num + "\n"} {
			put(filepath.Join(sys, name, k), v)
		}
	}
	add("3-1", "028e", "4") // some other Xbox controller
	if id, _ := findUSB(sys, dev); id != "" {
		t.Errorf("found %q", id)
	}
	add("3-2", "0b00", "12")
	node := filepath.Join(dev, "003", "012")
	if id, ok := findUSB(sys, dev); id != node || ok {
		t.Errorf("got %q %v", id, ok)
	}
	put(node, "")
	if _, ok := findUSB(sys, dev); !ok {
		t.Error("should be writable")
	}
}

func TestServerGuards(t *testing.T) {
	s, _ := newSession(t)
	srv := NewServer(s, func() error { return nil }, "127.0.0.1:1")
	do := func(host, token, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		r.Header.Set(tokenHeader, token)
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		return w
	}
	for _, c := range []struct {
		name, host, token, method, path, body string
		want                                  int
	}{
		{"ok", "127.0.0.1:1", srv.Token, "GET", "/api/state", "", 200},
		{"no token", "127.0.0.1:1", "", "GET", "/api/state", "", 403},
		{"bad token", "127.0.0.1:1", "x", "POST", "/api/save", "{}", 403},
		{"rebinding", "evil.example:1", srv.Token, "GET", "/api/state", "", 403},
		{"page", "127.0.0.1:1", "", "GET", "/", "", 200},
		{"bad json", "127.0.0.1:1", srv.Token, "POST", "/api/save", "{", 400},
		{"get cannot save", "127.0.0.1:1", srv.Token, "GET", "/api/save", "", 404},
	} {
		if w := do(c.host, c.token, c.method, c.path, c.body); w.Code != c.want {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	var st State
	if err := json.Unmarshal(do("127.0.0.1:1", srv.Token, "GET", "/api/state", "").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Profiles[0].Normal[0] != 0x07 || st.Profiles[0].Color != "#70ff5d" || len(st.Profiles[0].Normal) != len(protocol.Inputs) {
		t.Errorf("state = %+v", st.Profiles[0])
	}
}

func TestPreviewEndsOnClose(t *testing.T) {
	s, fake := newSession(t)
	if err := s.Preview("#ff0000"); err != nil {
		t.Fatal(err)
	}
	if err := s.Rumble(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if fake.Ended != 1 || len(fake.Rumbles) != 2 || fake.Rumbles[1] != (protocol.Motors{}) {
		t.Errorf("ended=%d rumbles=%v", fake.Ended, fake.Rumbles)
	}
}

// flaky fails the first writes after changing one page, like a loose cable.
type flaky struct {
	*device.Fake
	fails  int
	closed bool
}

func (f *flaky) WriteProfile(profile int, pages map[byte][]byte) error {
	if f.fails > 0 {
		f.fails--
		page := protocol.PageIDs(profile).MapStandard
		f.Pages[page] = slices.Clone(pages[page])
		return errors.New("cable")
	}
	return f.Fake.WriteProfile(profile, pages)
}

func (f *flaky) Close() { f.closed = true }

func TestFailedWriteIsUndone(t *testing.T) {
	for fails, want := range map[int]string{1: "wiederhergestellt", 2: "Backups"} {
		f := &flaky{Fake: device.NewFake(fixture.Pages()), fails: fails}
		s := NewSession(Platform{
			Find: func() (string, bool) { return "x", true },
			Open: func() (device.Controller, error) { return f, nil },
		}, &Backups{Dir: t.TempDir()}, false)
		p := profile(t, s, 1)
		p.Normal[0], p.Shift[0] = 0, 0
		_, err := s.Save(p)
		if err == nil || !strings.Contains(err.Error(), want) || !f.closed {
			t.Errorf("%d failures: err = %v, closed = %v", fails, err, f.closed)
		}
		if l, _ := s.backups.List(); len(l) != 1 {
			t.Errorf("%d backups", len(l))
		}
		if fails == 1 && !bytes.Equal(f.Pages[0x20], fixture.Pages()[0x20]) {
			t.Errorf("not undone: %x", f.Pages[0x20])
		}
	}
}

func TestClosedSessionStaysClosed(t *testing.T) {
	s, _ := newSession(t)
	s.Close()
	if st := s.State(); st.Status == StatusReady || s.current() != nil {
		t.Errorf("reopened: %+v", st)
	}
}

func TestConcurrentUse(t *testing.T) {
	s, _ := newSession(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				_ = s.Rumble()
				s.Live()
				s.State()
				s.op.Lock()
				s.drop()
				s.op.Unlock()
			}
		})
	}
	wg.Wait()
	s.Close()
}

func TestLiveAxes(t *testing.T) {
	s, fake := newSession(t)
	fake.SetAxes(protocol.Axes{LX: -32768, LY: 32767, RT: 1023})
	if l := s.Live(); !l.Connected || l.LX != -1 || l.LY != 1 || l.RX != 0 || l.RT != 1 || l.LT != 0 {
		t.Errorf("live = %+v", l)
	}
}

func TestTriggersAndStickDirections(t *testing.T) {
	s, fake := newSession(t)
	for code := 0x10; code <= 0x19; code++ {
		p := profile(t, s, 3)
		p.Normal[0] = code
		if got, err := s.Save(p); err != nil || got.Normal[0] != code || fake.Pages[0x24][1] != byte(code) {
			t.Errorf("code %02x: %v", code, err)
		}
	}
}
