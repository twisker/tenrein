// Package account manages per-node, per-harness isolated account profiles
// and quota tracking (PRD §7.7, FR-ACCT-01..05). Credentials live strictly
// in local profile directories and never cross the network (FR-SEC-10).
package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
)

// DefaultQuotaCooldown is how long a profile is treated as likely quota-limited
// after hitting BLOCKED_QUOTA when no exact reset time was parsed.
const DefaultQuotaCooldown = 5 * time.Hour

type fileData struct {
	Profiles []proto.Profile `json:"profiles"`
}

// Store persists account profiles in accounts.json.
type Store struct {
	path  string
	mu    sync.Mutex
	mtime time.Time
	data  fileData
}

// Open loads (or initializes) the profile store at path.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.reloadLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) reloadLocked() error {
	fi, err := os.Stat(s.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.ModTime().After(s.mtime) && !s.mtime.IsZero() {
		return nil
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var fd fileData
	if err := json.Unmarshal(b, &fd); err != nil {
		return fmt.Errorf("parse %s: %w", s.path, err)
	}
	s.data = fd
	s.mtime = fi.ModTime()
	return nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	if fi, err := os.Stat(s.path); err == nil {
		s.mtime = fi.ModTime()
	}
	return nil
}

func profileID(harness, name string) string {
	return strings.ToLower(harness) + ":" + strings.ToLower(name)
}

// Add registers a new isolated profile and creates its private directory.
// envVar is declared by the rule pack (e.g. CLAUDE_CONFIG_DIR, CODEX_HOME).
func (s *Store) Add(harness, name, envVar string) (proto.Profile, error) {
	harness = strings.ToLower(strings.TrimSpace(harness))
	name = strings.TrimSpace(name)
	if harness == "" || name == "" {
		return proto.Profile{}, errors.New("harness and profile name are required")
	}
	if strings.ContainsAny(name, `/\.: `) {
		return proto.Profile{}, fmt.Errorf("invalid profile name %q (use letters, digits, - or _)", name)
	}
	dir := paths.ProfileDir(harness, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return proto.Profile{}, err
	}
	env := map[string]string{}
	if envVar != "" {
		env[envVar] = dir
	}
	prof := proto.Profile{
		ID:        profileID(harness, name),
		Harness:   harness,
		Name:      name,
		Dir:       dir,
		Env:       env,
		Available: true,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadLocked()
	replaced := false
	for i := range s.data.Profiles {
		if s.data.Profiles[i].ID == prof.ID {
			s.data.Profiles[i] = prof
			replaced = true
			break
		}
	}
	if !replaced {
		s.data.Profiles = append(s.data.Profiles, prof)
	}
	if err := s.saveLocked(); err != nil {
		return proto.Profile{}, err
	}
	return prof, nil
}

// Remove deletes a profile record (and optionally its directory on disk).
func (s *Store) Remove(harness, name string, purgeDir bool) error {
	id := profileID(harness, name)
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadLocked()
	idx := -1
	var dir string
	for i, p := range s.data.Profiles {
		if p.ID == id {
			idx = i
			dir = p.Dir
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("profile %s/%s not found", harness, name)
	}
	s.data.Profiles = append(s.data.Profiles[:idx], s.data.Profiles[idx+1:]...)
	if err := s.saveLocked(); err != nil {
		return err
	}
	if purgeDir && dir != "" {
		_ = os.RemoveAll(dir)
	}
	return nil
}

// Get returns a profile by harness and name.
func (s *Store) Get(harness, name string) (proto.Profile, bool) {
	id := profileID(harness, name)
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadLocked()
	for _, p := range s.data.Profiles {
		if p.ID == id {
			p.Available = isAvailable(p, time.Now())
			return p, true
		}
	}
	return proto.Profile{}, false
}

// List returns profiles (filtered by harness when non-empty), sorted with
// available profiles first so switch pickers recommend ready accounts (FR-ACCT-04).
func (s *Store) List(harness string) []proto.Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadLocked()
	now := time.Now()
	var out []proto.Profile
	for _, p := range s.data.Profiles {
		if harness != "" && !strings.EqualFold(p.Harness, harness) {
			continue
		}
		p.Available = isAvailable(p, now)
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Available != out[j].Available {
			return out[i].Available
		}
		ti, tj := time.Time{}, time.Time{}
		if out[i].LastQuotaBlockAt != nil {
			ti = *out[i].LastQuotaBlockAt
		}
		if out[j].LastQuotaBlockAt != nil {
			tj = *out[j].LastQuotaBlockAt
		}
		if !ti.Equal(tj) {
			return ti.Before(tj) // never blocked or oldest block first
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Recommend picks the best available profile for harness, excluding current.
func (s *Store) Recommend(harness, current string) (proto.Profile, bool) {
	for _, p := range s.List(harness) {
		if strings.EqualFold(p.Name, current) {
			continue
		}
		return p, true
	}
	return proto.Profile{}, false
}

// RecordQuotaBlock records a BLOCKED_QUOTA event for a profile (FR-ACCT-04).
func (s *Store) RecordQuotaBlock(harness, name, resetAt string) {
	if harness == "" || name == "" {
		return
	}
	id := profileID(harness, name)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadLocked()
	for i := range s.data.Profiles {
		if s.data.Profiles[i].ID == id {
			s.data.Profiles[i].LastQuotaBlockAt = &now
			if resetAt != "" {
				s.data.Profiles[i].ResetAt = resetAt
			}
			_ = s.saveLocked()
			return
		}
	}
}

func isAvailable(p proto.Profile, now time.Time) bool {
	if p.LastQuotaBlockAt == nil {
		return true
	}
	return now.Sub(*p.LastQuotaBlockAt) >= DefaultQuotaCooldown
}
