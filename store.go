package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type siteSettings struct {
	Title, Tagline, URL, Theme string
	Home                       int
	Comments                   bool
}

type account struct {
	ID                   int
	Username, Name, Role string
	Password, Salt       string
}

type entry struct {
	ID, Author                               int
	Kind, Title, Slug, Body, Excerpt, Status string
	Categories, Tags                         []string
	Created, Updated, Published              time.Time
	Menu, Comments                           bool
	PreviousStatus                           string
	ImportedFrom                             string
	FeaturedMedia                            int
	FeaturedAlt                              string
}

func (e entry) Public(now time.Time) bool {
	return (e.Status == "published" || e.Status == "scheduled") && !e.Published.After(now)
}

func (e entry) URL() string { return "/" + e.Kind + "/" + e.Slug }

type comment struct {
	ID, Entry          int
	Name, Body, Status string
	Created            time.Time
}

type media struct {
	ID               int
	Name, File, MIME string
	Size             int64
	Created          time.Time
}

func (m media) URL() string { return "/media/" + m.File }

type session struct {
	User    int
	Expires time.Time
}

type database struct {
	NextID     int
	Settings   siteSettings
	Users      []account
	Entries    []entry
	Revisions  map[int][]entry
	Comments   []comment
	Media      []media
	Categories []category
	Sessions   map[string]session
}

func (d *database) id() int {
	d.NextID++
	return d.NextID
}

func (d database) user(id int) (account, bool) {
	for _, u := range d.Users {
		if u.ID == id {
			return u, true
		}
	}
	return account{}, false
}

func (d database) entry(id int) (entry, bool) {
	for _, e := range d.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return entry{}, false
}

type store struct {
	mu   sync.RWMutex
	path string
	data database
}

func openStore(dir string) (*store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "media"), 0700); err != nil {
		return nil, err
	}
	s := &store{path: filepath.Join(dir, "site.json")}
	raw, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("read site database: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.data.Sessions == nil {
		s.data.Sessions = make(map[string]session)
	}
	if s.data.Revisions == nil {
		s.data.Revisions = make(map[int][]entry)
	}
	for _, e := range s.data.Entries {
		s.data.ensureCategories(e.Categories)
	}
	return s, nil
}

// Snapshots are immutable. Every update works on its own copy and publishes it
// only after the replacement file has been written successfully.
func (s *store) read() database {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data
}

func (s *store) update(change func(*database) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next database
	raw, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	if err := change(&next); err != nil {
		return err
	}
	raw, err = json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".site-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(raw)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(file.Name(), s.path); err != nil {
		return err
	}
	s.data = next
	return nil
}
