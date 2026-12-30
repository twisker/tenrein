// Package rulepack implements the YAML-declared adapter configuration
// described in PRD §12 (FR-ADP-02): detection, screen rules, key mappings,
// hook event mapping, resume arguments, account env and handoff hints.
package rulepack

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/twisker/tenrein/internal/state"
)

// Pack is a parsed rule pack.
type Pack struct {
	ID          string            `yaml:"id"`
	Name        string            `yaml:"name"`
	Kind        string            `yaml:"kind"` // cli | web | gui
	MinVersion  string            `yaml:"min_version,omitempty"`
	MaxVersion  string            `yaml:"max_version,omitempty"`
	Verified    *bool             `yaml:"verified,omitempty"`
	Detect      Detect            `yaml:"detect"`
	Hooks       Hooks             `yaml:"hooks"`
	Screen      ScreenSettings    `yaml:"screen"`
	ScreenRules []ScreenRule      `yaml:"screen_rules"`
	Actions     map[string]Action `yaml:"actions"`
	Resume      Resume            `yaml:"resume"`
	Account     Account           `yaml:"account"`
	Handoff     Handoff           `yaml:"handoff"`

	// Source is where the pack was loaded from ("builtin" or a file path).
	Source string `yaml:"-"`

	compiled   []compiledRule
	ignore     []*regexp.Regexp
	titleRegex []*regexp.Regexp
}

// Detect describes how instances of this harness are recognised.
type Detect struct {
	ShimNames    []string `yaml:"shim_names"`
	ProcessNames []string `yaml:"process_names"`
	BundleIDs    []string `yaml:"bundle_ids,omitempty"`    // macOS bundle IDs (FR-GUI-02)
	AppIDs       []string `yaml:"app_ids,omitempty"`       // Windows AppUserModelID / Linux desktop ID
	WindowTitles []string `yaml:"window_titles,omitempty"` // regexes matched against window title
}

// Hooks describes the harness hook integration.
type Hooks struct {
	Installer string            `yaml:"installer"`
	EventMap  map[string]string `yaml:"event_map"`
}

// ScreenSettings tunes the screen rule engine.
type ScreenSettings struct {
	DebounceMS    int      `yaml:"debounce_ms"`
	MinDurationMS int      `yaml:"min_duration_ms"`
	SummaryIgnore []string `yaml:"summary_ignore"`
}

// ScreenRule maps screen text to a state. All non-empty conditions must hold.
type ScreenRule struct {
	State   string            `yaml:"state"`
	Any     []string          `yaml:"any"`  // at least one regex matches
	All     []string          `yaml:"all"`  // every regex matches
	None    []string          `yaml:"none"` // no regex matches
	Tail    int               `yaml:"tail"` // only inspect the last N non-empty lines (0 = whole screen)
	Extract map[string]string `yaml:"extract"`
}

// Action is a key/text sequence (CLI) or UI target (GUI) executed on an instance.
type Action struct {
	Keys     []string    `yaml:"keys,omitempty"`
	Text     string      `yaml:"text,omitempty"`
	Submit   bool        `yaml:"submit,omitempty"`
	Button   []string    `yaml:"button,omitempty"`    // GUI accessible button labels (FR-GUI-05)
	Input    []string    `yaml:"input,omitempty"`     // GUI accessible input field labels
	ClickRel *[2]float64 `yaml:"click_rel,omitempty"` // fallback window-relative [x, y] in 0..1
}

// Resume holds the arguments that resume the last session.
type Resume struct {
	Args []string `yaml:"args"`
}

// Account declares how per-profile credentials are isolated.
type Account struct {
	Env string `yaml:"env"`
}

// Handoff declares where transcripts live.
type Handoff struct {
	TranscriptGlob string `yaml:"transcript_glob"`
}

type compiledRule struct {
	state   state.Status
	any     []*regexp.Regexp
	all     []*regexp.Regexp
	none    []*regexp.Regexp
	tail    int
	extract map[string]*regexp.Regexp
}

// Match is the result of evaluating screen rules.
type Match struct {
	State   state.Status      `json:"state"`
	Rule    int               `json:"rule"`
	Extract map[string]string `json:"extract,omitempty"`
}

// Parse decodes and compiles a pack from YAML.
func Parse(data []byte, source string) (*Pack, error) {
	var p Pack
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	p.Source = source
	if err := p.compile(); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return &p, nil
}

func compileAll(exprs []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(exprs))
	for _, e := range exprs {
		re, err := regexp.Compile("(?m)" + e)
		if err != nil {
			return nil, fmt.Errorf("regex %q: %w", e, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func (p *Pack) compile() error {
	if p.ID == "" {
		return fmt.Errorf("missing id")
	}
	if p.Kind == "" {
		p.Kind = "cli"
	}
	if len(p.Detect.ShimNames) == 0 && p.Kind == "cli" {
		p.Detect.ShimNames = []string{p.ID}
	}
	for k, v := range p.Hooks.EventMap {
		if _, ok := state.Parse(v); !ok && v != "" && !strings.EqualFold(v, "ignore") {
			return fmt.Errorf("hooks.event_map[%s]: unknown state %q", k, v)
		}
	}
	p.compiled = p.compiled[:0]
	for i, r := range p.ScreenRules {
		st, ok := state.Parse(r.State)
		if !ok {
			return fmt.Errorf("screen_rules[%d]: unknown state %q", i, r.State)
		}
		if len(r.Any)+len(r.All) == 0 {
			return fmt.Errorf("screen_rules[%d]: needs at least one of any/all", i)
		}
		cr := compiledRule{state: st, tail: r.Tail, extract: map[string]*regexp.Regexp{}}
		var err error
		if cr.any, err = compileAll(r.Any); err != nil {
			return fmt.Errorf("screen_rules[%d].any: %w", i, err)
		}
		if cr.all, err = compileAll(r.All); err != nil {
			return fmt.Errorf("screen_rules[%d].all: %w", i, err)
		}
		if cr.none, err = compileAll(r.None); err != nil {
			return fmt.Errorf("screen_rules[%d].none: %w", i, err)
		}
		for name, expr := range r.Extract {
			re, err := regexp.Compile(expr)
			if err != nil {
				return fmt.Errorf("screen_rules[%d].extract.%s: %w", i, name, err)
			}
			cr.extract[name] = re
		}
		p.compiled = append(p.compiled, cr)
	}
	var err error
	if p.ignore, err = compileAll(p.Screen.SummaryIgnore); err != nil {
		return fmt.Errorf("screen.summary_ignore: %w", err)
	}
	if p.titleRegex, err = compileAll(p.Detect.WindowTitles); err != nil {
		return fmt.Errorf("detect.window_titles: %w", err)
	}
	for name, a := range p.Actions {
		if _, err := a.Bytes(); err != nil {
			return fmt.Errorf("actions.%s: %w", name, err)
		}
	}
	return nil
}

// Debounce returns the debounce window (default 800ms).
func (p *Pack) Debounce() time.Duration {
	if p.Screen.DebounceMS > 0 {
		return time.Duration(p.Screen.DebounceMS) * time.Millisecond
	}
	return 800 * time.Millisecond
}

// MinDuration returns the minimum time a screen state is held (default 0).
func (p *Pack) MinDuration() time.Duration {
	return time.Duration(p.Screen.MinDurationMS) * time.Millisecond
}

func tailLines(lines []string, n int) string {
	if n <= 0 {
		return strings.Join(lines, "\n")
	}
	out := make([]string, 0, n)
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			out = append(out, lines[i])
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return strings.Join(out, "\n")
}

// Evaluate runs the screen rules in order against screen text and returns
// the first match. ok is false when no rule matches.
func (p *Pack) Evaluate(screen string) (m Match, ok bool) {
	lines := strings.Split(screen, "\n")
	for i, r := range p.compiled {
		text := tailLines(lines, r.tail)
		if !r.matches(text) {
			continue
		}
		m = Match{State: r.state, Rule: i}
		for name, re := range r.extract {
			sm := re.FindStringSubmatch(text)
			if sm == nil {
				continue
			}
			val := sm[0]
			if idx := re.SubexpIndex("v"); idx > 0 {
				val = sm[idx]
			} else if len(sm) > 1 {
				val = sm[1]
			}
			if m.Extract == nil {
				m.Extract = map[string]string{}
			}
			m.Extract[name] = strings.TrimSpace(val)
		}
		return m, true
	}
	return Match{State: state.Unknown, Rule: -1}, false
}

func (r compiledRule) matches(text string) bool {
	if len(r.any) > 0 {
		hit := false
		for _, re := range r.any {
			if re.MatchString(text) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	for _, re := range r.all {
		if !re.MatchString(text) {
			return false
		}
	}
	for _, re := range r.none {
		if re.MatchString(text) {
			return false
		}
	}
	return true
}

// IgnoreLine reports whether a line should be skipped by the summariser.
func (p *Pack) IgnoreLine(line string) bool {
	for _, re := range p.ignore {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

// HookState maps a hook event key to a state. Keys are tried from most to
// least specific: "Event:subtype" then "Event". ignore is true when the pack
// explicitly ignores the event.
func (p *Pack) HookState(event, subtype string) (st state.Status, ignore, ok bool) {
	try := []string{}
	if subtype != "" {
		try = append(try, event+":"+subtype)
	}
	try = append(try, event)
	for _, k := range try {
		for mk, v := range p.Hooks.EventMap {
			if !strings.EqualFold(mk, k) {
				continue
			}
			if strings.EqualFold(v, "ignore") || v == "" {
				return state.Unknown, true, true
			}
			s, _ := state.Parse(v)
			return s, false, true
		}
	}
	return state.Unknown, false, false
}

// MatchesWindow reports whether a GUI window matches this pack's detect
// criteria (FR-GUI-02): bundle/app ID, process name, or window title regex.
func (p *Pack) MatchesWindow(process, appID, title string) bool {
	if p.Kind != "gui" {
		return false
	}
	if appID != "" {
		for _, id := range p.Detect.BundleIDs {
			if strings.EqualFold(id, appID) {
				return true
			}
		}
		for _, id := range p.Detect.AppIDs {
			if strings.EqualFold(id, appID) {
				return true
			}
		}
	}
	if process != "" {
		base := strings.ToLower(process)
		base = strings.TrimSuffix(base, ".exe")
		for _, pn := range p.Detect.ProcessNames {
			pn = strings.TrimSuffix(strings.ToLower(pn), ".exe")
			if pn != "" && pn == base {
				if len(p.titleRegex) == 0 {
					return true
				}
				for _, re := range p.titleRegex {
					if re.MatchString(title) {
						return true
					}
				}
				return false
			}
		}
	}
	if len(p.Detect.ProcessNames) == 0 && len(p.Detect.BundleIDs) == 0 && len(p.Detect.AppIDs) == 0 {
		for _, re := range p.titleRegex {
			if re.MatchString(title) {
				return true
			}
		}
	}
	return false
}

// Action returns the named action, if defined.
func (p *Pack) Action(name string) (Action, bool) {
	a, ok := p.Actions[name]
	return a, ok
}
