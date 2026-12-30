package rulepack

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

//go:embed builtin/*.yaml
var builtinFS embed.FS

// GenericID is the fallback pack used for unknown CLI commands.
const GenericID = "generic"

// Registry holds the loaded packs. User packs (in dir) override built-ins
// with the same id (FR-ADP-07).
type Registry struct {
	mu    sync.RWMutex
	dir   string
	packs map[string]*Pack
	errs  []error
}

// NewRegistry loads built-in packs plus any *.yaml/*.yml in userDir.
func NewRegistry(userDir string) *Registry {
	r := &Registry{dir: userDir}
	r.Reload()
	return r
}

// Reload re-reads every pack. Invalid user packs are reported via Errors and
// skipped; they never replace a working built-in.
func (r *Registry) Reload() {
	packs := map[string]*Pack{}
	var errs []error

	entries, _ := fs.ReadDir(builtinFS, "builtin")
	for _, e := range entries {
		data, err := builtinFS.ReadFile("builtin/" + e.Name())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		p, err := Parse(data, "builtin:"+e.Name())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		packs[p.ID] = p
	}

	if r.dir != "" {
		files, _ := os.ReadDir(r.dir)
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !(strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")) {
				continue
			}
			path := filepath.Join(r.dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			p, err := Parse(data, path)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			packs[p.ID] = p
		}
	}

	r.mu.Lock()
	r.packs = packs
	r.errs = errs
	r.mu.Unlock()
}

// Errors returns problems found during the last load.
func (r *Registry) Errors() []error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]error(nil), r.errs...)
}

// Get returns a pack by id.
func (r *Registry) Get(id string) (*Pack, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.packs[id]
	return p, ok
}

// List returns all packs sorted by id.
func (r *Registry) List() []*Pack {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Pack, 0, len(r.packs))
	for _, p := range r.packs {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ForCommand finds the pack whose shim_names contain the command name
// (case-insensitive, extension stripped). Falls back to the generic pack.
func (r *Registry) ForCommand(name string) *Pack {
	base := strings.ToLower(filepath.Base(name))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.packs))
	for id := range r.packs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, s := range r.packs[id].Detect.ShimNames {
			if strings.EqualFold(s, base) {
				return r.packs[id]
			}
		}
	}
	return r.packs[GenericID]
}

// ForWindow finds the first GUI rule pack matching a window's process name,
// bundle/app ID, or title (FR-GUI-02). Returns nil if no GUI pack matches.
func (r *Registry) ForWindow(process, appID, title string) *Pack {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.packs))
	for id := range r.packs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if r.packs[id].MatchesWindow(process, appID, title) {
			return r.packs[id]
		}
	}
	return nil
}

// MustGet is like Get but returns the generic pack when id is unknown.
func (r *Registry) MustGet(id string) *Pack {
	if p, ok := r.Get(id); ok {
		return p
	}
	p, ok := r.Get(GenericID)
	if !ok {
		panic(fmt.Sprintf("rulepack: built-in %q missing", GenericID))
	}
	return p
}
