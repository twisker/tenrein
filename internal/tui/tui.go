// Package tui is the terminal controller (`tenrein tui`, FR-TUI-*).
package tui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/i18n"
	"github.com/twisker/tenrein/internal/node"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// Views (FR-TUI-04).
const (
	viewNode = iota
	viewNeeds
	viewProject
	viewHarness
	viewCount
)

var viewKeys = []string{"view.all", "view.needs", "view.project", "view.harness"}

type row struct {
	header string
	id     string
}

type model struct {
	c    *client.Client
	l    i18n.Lang
	self string

	w, h int

	insts map[string]proto.Instance
	rows  []row
	sel   string // selected instance id

	view      int
	filter    string
	mode      string // "" | input | filter | confirm
	input     textinput.Model
	confirmOp string

	flash   string
	flashAt time.Time

	snap    *proto.Snapshot
	snapFor string

	connected bool
	connErr   error
	sub       *client.Subscription
	ctx       context.Context
	cancel    context.CancelFunc
}

type (
	subMsg struct {
		sub *client.Subscription
		err error
	}
	evMsg struct {
		ev proto.InstanceEvent
		ok bool
	}
	snapMsg struct {
		id   string
		snap *proto.Snapshot
	}
	actMsg struct {
		verb, id string
		res      *proto.ActionResult
		err      error
	}
	tickMsg   time.Time
	attachMsg struct{ err error }
)

// Run starts the TUI.
func Run(lang i18n.Lang, self string) error {
	ti := textinput.New()
	ti.CharLimit = 4000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &model{c: client.Local(), l: lang, self: self, insts: map[string]proto.Instance{}, input: ti, ctx: ctx, cancel: cancel}
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.connect(), tick())
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) connect() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Second) // first screen < 2s (FR-TUI-05)
		defer cancel()
		_ = ctx
		sub, err := m.c.Subscribe(m.ctx)
		return subMsg{sub, err}
	}
}

func (m *model) next() tea.Cmd {
	if m.sub == nil {
		return nil
	}
	ch := m.sub.Events
	return func() tea.Msg {
		ev, ok := <-ch
		return evMsg{ev, ok}
	}
}

func (m *model) fetchSnap() tea.Cmd {
	id := m.sel
	in, ok := m.insts[id]
	if !ok || !in.Has(proto.CapAttach) || in.State.Status == state.Stopped {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
		defer cancel()
		var s proto.Snapshot
		if err := m.c.Call(ctx, "instance.snapshot", proto.SnapshotParams{ID: id}, &s); err != nil {
			return snapMsg{id, nil}
		}
		return snapMsg{id, &s}
	}
}

func (m *model) act(verb string, p proto.SendParams) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		var res proto.ActionResult
		err := m.c.Call(ctx, "action."+verb, p, &res)
		return actMsg{verb, p.ID, &res, err}
	}
}

func (m *model) say(s string) { m.flash, m.flashAt = s, time.Now() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.input.Width = max(20, m.w-40)
		return m, nil

	case subMsg:
		if msg.err != nil {
			m.connected, m.connErr = false, msg.err
			return m, nil
		}
		m.sub, m.connected, m.connErr = msg.sub, true, nil
		m.insts = map[string]proto.Instance{}
		for _, in := range msg.sub.Initial {
			m.insts[in.ID] = in
		}
		m.rebuild()
		return m, tea.Batch(m.next(), m.fetchSnap())

	case evMsg:
		if !msg.ok {
			m.connected, m.sub = false, nil
			m.connErr = client.ErrNodeDown
			return m, nil
		}
		if msg.ev.Type == "remove" {
			delete(m.insts, msg.ev.ID)
		} else if msg.ev.Instance != nil {
			m.insts[msg.ev.Instance.ID] = *msg.ev.Instance
		}
		m.rebuild()
		return m, m.next()

	case snapMsg:
		if msg.id == m.sel {
			m.snap, m.snapFor = msg.snap, msg.id
		}
		return m, nil

	case actMsg:
		if msg.err != nil {
			var pe *proto.Error
			if errors.As(msg.err, &pe) {
				m.say("✗ " + pe.Message)
			} else {
				m.say("✗ " + msg.err.Error())
			}
		} else {
			s := fmt.Sprintf(m.l.T("done"), msg.id, msg.verb)
			if msg.res != nil && msg.res.Queued {
				s += m.l.T("queued")
			}
			m.say("✓ " + s)
		}
		return m, m.fetchSnap()

	case attachMsg:
		if msg.err != nil {
			m.say("✗ " + msg.err.Error())
		}
		return m, m.fetchSnap()

	case tickMsg:
		cmds := []tea.Cmd{tick()}
		if !m.connected {
			cmds = append(cmds, m.connect())
		} else {
			cmds = append(cmds, m.fetchSnap())
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *model) selected() (proto.Instance, bool) {
	in, ok := m.insts[m.sel]
	return in, ok
}

func (m *model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.mode {
	case "input", "filter":
		switch k.Type {
		case tea.KeyEsc:
			m.mode = ""
			m.input.Blur()
			if m.mode == "filter" {
				m.filter = ""
			}
			m.rebuild()
			return m, nil
		case tea.KeyEnter:
			val := m.input.Value()
			mode := m.mode
			m.mode = ""
			m.input.Blur()
			if mode == "filter" {
				m.filter = val
				m.rebuild()
				return m, nil
			}
			if in, ok := m.selected(); ok && strings.TrimSpace(val) != "" {
				return m, m.act("send", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}, Text: val})
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		if m.mode == "filter" {
			m.filter = m.input.Value()
			m.rebuild()
		}
		return m, cmd
	case "confirm":
		m.mode = ""
		if strings.EqualFold(k.String(), "y") {
			if in, ok := m.selected(); ok {
				return m, m.act(m.confirmOp, proto.SendParams{IDParams: proto.IDParams{ID: in.ID, Confirm: true, Force: true}})
			}
		}
		m.say("")
		return m, nil
	}

	in, has := m.selected()
	switch k.String() {
	case "q", "ctrl+c":
		if m.sub != nil {
			m.sub.Close()
		}
		m.cancel()
		return m, tea.Quit
	case "up", "k":
		m.move(-1)
		return m, m.fetchSnap()
	case "down", "j":
		m.move(1)
		return m, m.fetchSnap()
	case "v":
		m.view = (m.view + 1) % viewCount
		m.rebuild()
		m.say(m.l.T(viewKeys[m.view]))
		return m, nil
	case "/":
		m.mode = "filter"
		m.input.Prompt = m.l.T("filter prompt")
		m.input.SetValue(m.filter)
		m.input.Focus()
		return m, textinput.Blink
	case "?":
		m.say(m.l.T("help"))
		return m, nil
	}
	if !has {
		return m, nil
	}
	switch k.String() {
	case "a":
		return m, m.act("approve", proto.SendParams{IDParams: proto.IDParams{ID: in.ID, Rev: in.State.Rev}})
	case "d":
		return m, m.act("deny", proto.SendParams{IDParams: proto.IDParams{ID: in.ID, Rev: in.State.Rev}})
	case "c":
		return m, m.act("continue", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}})
	case "i":
		m.mode = "input"
		m.input.Prompt = m.l.T("send prompt")
		m.input.SetValue("")
		m.input.Focus()
		return m, textinput.Blink
	case "x":
		m.mode, m.confirmOp = "confirm", "interrupt"
		m.say(fmt.Sprintf(m.l.T("confirm"), m.l.T("interrupt"), in.DisplayName()))
		return m, nil
	case "t", "enter":
		if !in.Has(proto.CapAttach) {
			m.say(m.l.T("no screen"))
			return m, nil
		}
		c := exec.Command(m.self, "attach", in.ID)
		return m, tea.ExecProcess(c, func(err error) tea.Msg { return attachMsg{err} })
	case "s":
		m.say(fmt.Sprintf(m.l.T("not yet"), m.l.T("switch account")))
	case "h":
		m.say(fmt.Sprintf(m.l.T("not yet"), m.l.T("handoff")))
	}
	return m, nil
}

func (m *model) move(d int) {
	var ids []string
	for _, r := range m.rows {
		if r.id != "" {
			ids = append(ids, r.id)
		}
	}
	if len(ids) == 0 {
		return
	}
	idx := 0
	for i, id := range ids {
		if id == m.sel {
			idx = i
		}
	}
	idx = (idx + d + len(ids)) % len(ids)
	m.sel = ids[idx]
	m.snap = nil
}

// rebuild recomputes visible rows for the current view and filter.
func (m *model) rebuild() {
	list := make([]proto.Instance, 0, len(m.insts))
	f := strings.ToLower(m.filter)
	for _, in := range m.insts {
		if m.view == viewNeeds && !in.State.Status.NeedsMe() {
			continue
		}
		if f != "" && !strings.Contains(strings.ToLower(in.DisplayName()+" "+string(in.State.Status)+" "+in.ID), f) {
			continue
		}
		list = append(list, in)
	}
	node.SortInstances(list)

	group := func(in proto.Instance) string {
		switch m.view {
		case viewProject:
			return in.Project
		case viewHarness:
			return in.Harness
		case viewNeeds:
			return ""
		}
		return in.NodeName
	}
	groups := map[string][]proto.Instance{}
	var order []string
	for _, in := range list {
		g := group(in)
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], in)
	}
	if m.view == viewProject || m.view == viewHarness {
		sort.Strings(order)
	}
	m.rows = m.rows[:0]
	found := false
	for _, g := range order {
		if g != "" {
			m.rows = append(m.rows, row{header: g})
		}
		for _, in := range groups[g] {
			m.rows = append(m.rows, row{id: in.ID})
			if in.ID == m.sel {
				found = true
			}
		}
	}
	if !found {
		m.sel = ""
		for _, r := range m.rows {
			if r.id != "" {
				m.sel = r.id
				break
			}
		}
	}
}

// ---- rendering ----

var (
	colors = map[state.Light]lipgloss.Color{
		state.Green: "42", state.Yellow: "220", state.Blue: "39", state.Orange: "208",
		state.Red: "196", state.Black: "240", state.White: "250",
	}
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("62")).Padding(0, 1)
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("245"))
	selStyle    = lipgloss.NewStyle().Background(lipgloss.Color("237")).Bold(true)
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238"))
	labelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Width(9)
)

func dot(s state.Status) string {
	glyph := "●"
	if s == state.NodeOffline {
		glyph = "◌"
	}
	st := lipgloss.NewStyle().Foreground(colors[s.Light()])
	if s == state.BlockedQuota {
		st = st.Blink(true)
	}
	return st.Render(glyph)
}

func trunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func (m *model) View() string {
	if m.w == 0 {
		return m.l.T("connecting")
	}
	top := titleStyle.Render(m.l.T("title")) + " " + dimStyle.Render(m.l.T(viewKeys[m.view]))
	if m.filter != "" {
		top += dimStyle.Render("  /" + m.filter)
	}
	if !m.connected {
		top += "  " + lipgloss.NewStyle().Foreground(colors[state.Red]).Render(m.l.T("node offline"))
	}

	bodyH := max(5, m.h-4)
	leftW := min(46, max(28, m.w*2/5))
	rightW := max(20, m.w-leftW-4)

	left := m.renderList(leftW, bodyH)
	right := m.renderDetail(rightW, bodyH)
	body := lipgloss.JoinHorizontal(lipgloss.Top,
		boxStyle.Width(leftW).Height(bodyH).Render(left),
		boxStyle.Width(rightW).Height(bodyH).Render(right))

	var bottom string
	switch {
	case m.mode == "input" || m.mode == "filter":
		bottom = m.input.View()
	case m.flash != "" && time.Since(m.flashAt) < 8*time.Second:
		bottom = trunc(m.flash, m.w)
	default:
		bottom = dimStyle.Render(trunc(m.l.T("help"), m.w))
	}
	return lipgloss.JoinVertical(lipgloss.Left, top, body, bottom)
}

func (m *model) renderList(w, h int) string {
	if len(m.rows) == 0 {
		if !m.connected {
			return dimStyle.Render(trunc(m.l.T("node offline"), w))
		}
		return dimStyle.Width(w).Render(m.l.T("no instances"))
	}
	var lines []string
	selLine := 0
	for _, r := range m.rows {
		if r.header != "" {
			lines = append(lines, headerStyle.Render(trunc("▾ "+r.header, w)))
			continue
		}
		in := m.insts[r.id]
		label := in.Harness + "@" + in.Project
		if m.view == viewHarness {
			label = in.Project
		}
		meta := ""
		if in.Account != "" {
			meta = " " + in.Account
		}
		if in.AttachLevel == proto.AttachHook {
			meta += " (ro)"
		}
		line := " " + dot(in.State.Status) + " " + trunc(label+meta, w-3)
		if r.id == m.sel {
			selLine = len(lines)
			line = selStyle.Width(w).Render(line)
		}
		lines = append(lines, line)
	}
	// Scroll to keep the selection visible.
	if len(lines) > h {
		start := max(0, min(selLine-h/2, len(lines)-h))
		lines = lines[start : start+h]
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderDetail(w, h int) string {
	in, ok := m.selected()
	if !ok {
		return ""
	}
	st := lipgloss.NewStyle().Foreground(colors[in.State.Status.Light()]).Bold(true).Render(string(in.State.Status))
	kv := func(k, v string) string { return labelStyle.Render(m.l.T(k)) + trunc(v, w-10) }
	lines := []string{
		lipgloss.NewStyle().Bold(true).Render(trunc(in.DisplayName(), w)) + dimStyle.Render("  "+in.ID),
		labelStyle.Render(m.l.T("state")) + st + dimStyle.Render(fmt.Sprintf("  %s %s · rev %d", m.l.T("since"), ago(in.State.Since), in.State.Rev)),
		kv("via", fmt.Sprintf("%s — %s", in.State.Source, in.State.Reason)),
	}
	if v := in.State.Extract["reset_at"]; v != "" {
		lines = append(lines, kv("state", "resets "+v))
	}
	cwd := in.Cwd
	if in.GitBranch != "" {
		cwd += "  (" + in.GitBranch + ")"
	}
	lines = append(lines, kv("cwd", cwd), kv("adapter", fmt.Sprintf("%s · level %s · pid %d", in.Adapter, in.AttachLevel, in.PID)))
	if in.State.Summary != "" {
		lines = append(lines, kv("summary", in.State.Summary))
	}
	lines = append(lines, dimStyle.Render(strings.Repeat("─", w)))

	room := h - len(lines)
	if room <= 0 {
		return strings.Join(lines[:h], "\n")
	}
	if !in.Has(proto.CapAttach) {
		lines = append(lines, dimStyle.Render(m.l.T("no screen")))
	} else if m.snap != nil && m.snapFor == in.ID {
		sl := strings.Split(strings.TrimRight(m.snap.Screen, "\n "), "\n")
		if len(sl) > room {
			sl = sl[len(sl)-room:]
		}
		for _, l := range sl {
			lines = append(lines, trunc(l, w))
		}
	}
	return strings.Join(lines, "\n")
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
}
