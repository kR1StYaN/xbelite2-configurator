package gui

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"xbelite2-configurator/internal/protocol"
)

// Backup is one stored profile, with the raw pages as read from the controller.
type Backup struct {
	ID      string            `json:"id"`
	Time    time.Time         `json:"time"`
	Profile int               `json:"profile"`
	Pages   map[string]string `json:"pages,omitempty"` // hex page ID -> hex data

	pages map[byte][]byte
}

// Backups keeps profile backups as JSON files in a directory.
type Backups struct{ Dir string }

var backupID = regexp.MustCompile(`^\d{8}-\d{6}-\d{3}-p[123]$`)

func (b *Backups) Save(profile int, pages map[byte][]byte) error {
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return err
	}
	bk := Backup{Time: time.Now(), Profile: profile, Pages: map[string]string{}}
	for { // never replace an earlier backup
		bk.ID = fmt.Sprintf("%s-%03d-p%d", bk.Time.Format("20060102-150405"), bk.Time.Nanosecond()/1e6, profile)
		if _, err := os.Stat(filepath.Join(b.Dir, bk.ID+".json")); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		bk.Time = bk.Time.Add(time.Millisecond)
	}
	for page, data := range pages {
		bk.Pages[fmt.Sprintf("%02x", page)] = hex.EncodeToString(data)
	}
	js, err := json.MarshalIndent(bk, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(b.Dir, bk.ID+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(js, '\n'))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(b.Dir, bk.ID+".json"))
}

// List returns the backups without their pages, newest first.
func (b *Backups) List() ([]Backup, error) {
	entries, err := os.ReadDir(b.Dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	out := []Backup{}
	for _, e := range slices.Backward(entries) { // ReadDir sorts by name, so by time
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		if bk, err := b.Load(id); err == nil {
			bk.Pages = nil
			out = append(out, bk)
		}
	}
	return out, nil
}

// Load reads a backup and checks that it is a complete profile.
func (b *Backups) Load(id string) (Backup, error) {
	if !backupID.MatchString(id) {
		return Backup{}, fmt.Errorf("%w: Backup %q", errBadInput, id)
	}
	js, err := os.ReadFile(filepath.Join(b.Dir, id+".json"))
	if err != nil {
		return Backup{}, err
	}
	var bk Backup
	if err := json.Unmarshal(js, &bk); err != nil {
		return Backup{}, fmt.Errorf("Backup %s ist beschädigt: %w", id, err)
	}
	if !slices.Contains(protocol.Profiles, bk.Profile) {
		return Backup{}, fmt.Errorf("Backup %s ist beschädigt: Profil %d", id, bk.Profile)
	}
	bk.ID, bk.pages = id, map[byte][]byte{}
	for _, page := range protocol.PageIDs(bk.Profile).WriteOrder() {
		d, err := hex.DecodeString(bk.Pages[fmt.Sprintf("%02x", page)])
		if err != nil || len(d) != protocol.PageSize(page) {
			return Backup{}, fmt.Errorf("Backup %s ist beschädigt: Seite 0x%02x", id, page)
		}
		bk.pages[page] = d
	}
	return bk, nil
}
