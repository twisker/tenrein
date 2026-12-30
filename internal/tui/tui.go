// Package tui is the multi-node terminal controller (`tenrein tui`, FR-TUI-*).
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
	header  string
	offline bool // header belongs to an offline node
	id      string
}

type nodeConn struct {
	target     *client.NodeTarget
	client     *client.Client
	sub        *client.Subscription
	online     bool
	connecting bool
	lastSeen   time.Time
	err        error
}

type model struct {
	pool *client.Pool
	l    i18n.Lang
	self string

	w, h int

	nodes  map[string]*nodeConn // key: target.ID
	insts  map[string]proto.Instance
	owner  map[string]string // instance id -> node target.ID
	marked map[string]bool   // multi-selected instance IDs (Space)
	rows   []row
	sel    string // selected instance id

	view       int
	filter     string
	mode       string // "" | input | filter | switch_in | handoff_in | confirm
	input      textinput.Model
	confirmOp  string
	confirmArg string

	flash   string
	flashAt time.Time

	snap    *proto.Snapshot
	snapFor string

	ctx    context.Context
	cancel context.CancelFunc
}

type (
	rosterMsg struct{}
	subMsg    struct {
		nodeID string
		client *client.Client
		sub    *client.Subscription
		err    error
	}
	evMsg struct {
		nodeID string
		ev     proto.InstanceEvent
		ok     bool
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
	handoffMsg struct {
		res *proto.HandoffResult
		err error
	}
	batchMsg struct {
		ok, total int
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
	pool := client.NewPool()
	m := &model{
		pool:   pool,
		l:      lang,
		self:   self,
		nodes:  map[string]*nodeConn{},
		insts:  map[string]proto.Instance{},
		owner:  map[string]string{},
		marked: map[string]bool{},
		input:  ti,
		ctx:    ctx,
		cancel: cancel,
	}
	for _, t := range pool.Targets() {
		m.nodes[t.ID] = &nodeConn{target: t, client: t.Client}
	}
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{tick(), m.syncRoster()}
	// Connect to all known nodes in parallel so the first screen appears in <2s (FR-TUI-05).
	for id, nc := range m.nodes {
		nc.connecting = true
		cmds = append(cmds, m.connectNode(id, nc.target))
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) syncRoster() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
		defer cancel()
		_, _ = m.pool.SyncRoster(ctx)
		return rosterMsg{}
	}
}

func (m *model) connectNode(nodeID string, t *client.NodeTarget) tea.Cmd {
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(m.ctx, 2*time.Second)
		c, err := m.pool.ConnectTarget(cctx, t)
		cancel()
		if err != nil {
			return subMsg{nodeID: nodeID, err: err}
		}
		sub, err := c.Subscribe(m.ctx)
		return subMsg{nodeID: nodeID, client: c, sub: sub, err: err}
	}
}

func (m *model) next(nodeID string, sub *client.Subscription) tea.Cmd {
	if sub == nil {
		return nil
	}
	ch := sub.Events
	return func() tea.Msg {
		ev, ok := <-ch
		return evMsg{nodeID: nodeID, ev: ev, ok: ok}
	}
}

func (m *model) clientFor(instID string) *client.Client {
	if nid, ok := m.owner[instID]; ok {
		if nc, ok := m.nodes[nid]; ok && nc.client != nil {
			return nc.client
		}
	}
	return nil
}

func (m *model) fetchSnap() tea.Cmd {
	id := m.sel
	in, ok := m.insts[id]
	if !ok || !in.Has(proto.CapAttach) || in.State.Status == state.Stopped {
		return nil
	}
	c := m.clientFor(id)
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
		defer cancel()
		var s proto.Snapshot
		if err := c.Call(ctx, "instance.snapshot", proto.SnapshotParams{ID: id}, &s); err != nil {
			return snapMsg{id, nil}
		}
		return snapMsg{id, &s}
	}
}

func (m *model) act(verb string, p proto.SendParams) tea.Cmd {
	c := m.clientFor(p.ID)
	if c == nil {
		return func() tea.Msg { return actMsg{verb: verb, id: p.ID, err: client.ErrNodeDown} }
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		var res proto.ActionResult
		err := c.Call(ctx, "action."+verb, p, &res)
		return actMsg{verb, p.ID, &res, err}
	}
}

func (m *model) switchAcct(id, profile string) tea.Cmd {
	c := m.clientFor(id)
	if c == nil {
		return func() tea.Msg { return actMsg{verb: "switch", id: id, err: client.ErrNodeDown} }
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		defer cancel()
		var res proto.ActionResult
		err := c.Call(ctx, "account.switch", proto.AccountSwitchParams{ID: id, Profile: profile, Confirm: true}, &res)
		return actMsg{verb: "switch", id: id, res: &res, err: err}
	}
}

func (m *model) doHandoff(id, target string) tea.Cmd {
	c := m.clientFor(id)
	if c == nil {
		return func() tea.Msg { return handoffMsg{err: client.ErrNodeDown} }
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		defer cancel()
		var res proto.HandoffResult
		err := c.Call(ctx, "handoff.execute", proto.HandoffExecuteParams{ID: id, TargetHarness: target, Confirm: true}, &res)
		return handoffMsg{res: &res, err: err}
	}
}

func (m *model) batchApprove(ids []string) tea.Cmd {
	type call struct {
		c  *client.Client
		in proto.Instance
	}
	var calls []call
	for _, id := range ids {
		if in, ok := m.insts[id]; ok {
			if c := m.clientFor(id); c != nil {
				calls = append(calls, call{c, in})
			}
		}
	}
	return func() tea.Msg {
		okCount := 0
		for _, cl := range calls {
			ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
			var res proto.ActionResult
			err := cl.c.Call(ctx, "action.approve", proto.SendParams{IDParams: proto.IDParams{ID: cl.in.ID, Rev: cl.in.State.Rev}}, &res)
			cancel()
			if err == nil {
				okCount++
			}
		}
		return batchMsg{ok: okCount, total: len(calls)}
	}
}

func (m *model) say(s string) { m.flash, m.flashAt = s, time.Now() }

func (m *model) anyOnline() bool {
	for _, nc := range m.nodes {
		if nc.online {
			return true
		}
	}
	return false
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.input.Width = max(20, m.w-40)
		return m, nil

	case rosterMsg:
		var cmds []tea.Cmd
		for _, t := range m.pool.Targets() {
			if _, exists := m.nodes[t.ID]; !exists {
				nc := &nodeConn{target: t, client: t.Client, connecting: true}
				m.nodes[t.ID] = nc
				cmds = append(cmds, m.connectNode(t.ID, t))
			}
		}
		m.rebuild()
		return m, tea.Batch(cmds...)

	case subMsg:
		nc, ok := m.nodes[msg.nodeID]
		if !ok {
			if msg.sub != nil {
				msg.sub.Close()
			}
			return m, nil
		}
		nc.connecting = false
		if msg.err != nil {
			nc.online, nc.err = false, msg.err
			m.rebuild()
			return m, nil
		}
		nc.client, nc.sub, nc.online, nc.err, nc.lastSeen = msg.client, msg.sub, true, nil, time.Now()
		// Replace instances belonging to this node.
		for id, oid := range m.owner {
			if oid == msg.nodeID {
				delete(m.insts, id)
				delete(m.owner, id)
			}
		}
		for _, in := range msg.sub.Initial {
			m.insts[in.ID] = in
			m.owner[in.ID] = msg.nodeID
		}
		m.rebuild()
		return m, tea.Batch(m.next(msg.nodeID, msg.sub), m.fetchSnap())

	case evMsg:
		nc, ok := m.nodes[msg.nodeID]
		if !ok {
			return m, nil
		}
		if !msg.ok {
			nc.online, nc.sub = false, nil
			nc.err = client.ErrNodeDown
			// Drop stale live instances from the disconnected node so NODE_OFFLINE is clear.
			for id, oid := range m.owner {
				if oid == msg.nodeID {
					delete(m.insts, id)
					delete(m.owner, id)
				}
			}
			m.rebuild()
			return m, nil
		}
		nc.lastSeen = time.Now()
		if msg.ev.Type == "remove" {
			delete(m.insts, msg.ev.ID)
			delete(m.owner, msg.ev.ID)
		} else if msg.ev.Instance != nil {
			m.insts[msg.ev.Instance.ID] = *msg.ev.Instance
			m.owner[msg.ev.Instance.ID] = msg.nodeID
		}
		m.rebuild()
		return m, m.next(msg.nodeID, nc.sub)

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

	case handoffMsg:
		if msg.err != nil {
			m.say("✗ " + msg.err.Error())
		} else if msg.res != nil {
			m.say(fmt.Sprintf("✓ handoff → %s [%s]", msg.res.TargetHarness, msg.res.NewInstanceID))
		}
		return m, nil

	case batchMsg:
		m.marked = map[string]bool{}
		m.say(fmt.Sprintf(m.l.T("batch done"), msg.ok, msg.total))
		return m, m.fetchSnap()

	case attachMsg:
		if msg.err != nil {
			m.say("✗ " + msg.err.Error())
		}
		return m, m.fetchSnap()

	case tickMsg:
		cmds := []tea.Cmd{tick()}
		for id, nc := range m.nodes {
			if !nc.online && !nc.connecting {
				nc.connecting = true
				cmds = append(cmds, m.connectNode(id, nc.target))
			}
		}
		if m.anyOnline() {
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
	case "input", "filter", "switch_in", "handoff_in":
		switch k.Type {
		case tea.KeyEsc:
			prev := m.mode
			m.mode = ""
			m.input.Blur()
			if prev == "filter" {
				m.filter = ""
			}
			m.rebuild()
			return m, nil
		case tea.KeyEnter:
			val := strings.TrimSpace(m.input.Value())
			mode := m.mode
			m.mode = ""
			m.input.Blur()
			switch mode {
			case "filter":
				m.filter = val
				m.rebuild()
				return m, nil
			case "input":
				if in, ok := m.selected(); ok && val != "" {
					return m, m.act("send", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}, Text: val})
				}
			case "switch_in":
				if in, ok := m.selected(); ok {
					m.mode, m.confirmOp, m.confirmArg = "confirm", "switch", val
					disp := val
					if disp == "" {
						disp = "recommended"
					}
					m.say(fmt.Sprintf(m.l.T("confirm switch"), in.DisplayName(), disp))
				}
			case "handoff_in":
				if in, ok := m.selected(); ok && val != "" {
					m.mode, m.confirmOp, m.confirmArg = "confirm", "handoff", val
					m.say(fmt.Sprintf(m.l.T("confirm handoff"), in.DisplayName(), val))
				}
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
		op, arg := m.confirmOp, m.confirmArg
		m.mode, m.confirmOp, m.confirmArg = "", "", ""
		if strings.EqualFold(k.String(), "y") {
			if in, ok := m.selected(); ok {
				switch op {
				case "switch":
					return m, m.switchAcct(in.ID, arg)
				case "handoff":
					return m, m.doHandoff(in.ID, arg)
				default:
					return m, m.act(op, proto.SendParams{IDParams: proto.IDParams{ID: in.ID, Confirm: true, Force: true}})
				}
			}
		}
		m.say("")
		return m, nil
	}

	in, has := m.selected()
	switch k.String() {
	case "q", "ctrl+c":
		for _, nc := range m.nodes {
			if nc.sub != nil {
				nc.sub.Close()
			}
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
	case " ":
		if m.marked[in.ID] {
			delete(m.marked, in.ID)
		} else {
			m.marked[in.ID] = true
		}
		return m, nil
	case "A":
		var ids []string
		if len(m.marked) > 0 {
			for id := range m.marked {
				ids = append(ids, id)
			}
		} else {
			for id, inst := range m.insts {
				if inst.State.Status == state.WaitingApproval {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			return m, nil
		}
		return m, m.batchApprove(ids)
	case "s":
		m.mode = "switch_in"
		m.input.Prompt = m.l.T("switch prompt")
		m.input.SetValue("")
		m.input.Focus()
		return m, textinput.Blink
	case "h":
		m.mode = "handoff_in"
		m.input.Prompt = m.l.T("handoff prompt")
		def := "codex"
		if strings.EqualFold(in.Adapter, "codex") {
			def = "claude"
		}
		m.input.SetValue(def)
		m.input.Focus()
		return m, textinput.Blink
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
	// Show offline nodes in the node view (FR-NET-08).
	if m.view == viewNode && m.filter == "" {
		var off []*nodeConn
		for _, nc := range m.nodes {
			if !nc.online {
				off = append(off, nc)
			}
		}
		sort.Slice(off, func(i, j int) bool { return off[i].target.Name < off[j].target.Name })
		for _, nc := range off {
			label := nc.target.Name + "  NODE_OFFLINE"
			if !nc.lastSeen.IsZero() {
				label += " (" + ago(nc.lastSeen) + ")"
			}
			m.rows = append(m.rows, row{header: label, offline: true})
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
	onlineCount := 0
	for _, nc := range m.nodes {
		if nc.online {
			onlineCount++
		}
	}
	top := titleStyle.Render(m.l.T("title")) + " " + dimStyle.Render(m.l.T(viewKeys[m.view]))
	if len(m.nodes) > 1 {
		top += dimStyle.Render(fmt.Sprintf("  [%d/%d nodes]", onlineCount, len(m.nodes)))
	}
	if m.filter != "" {
		top += dimStyle.Render("  /" + m.filter)
	}
	if !m.anyOnline() {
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
	case m.mode == "input" || m.mode == "filter" || m.mode == "switch_in" || m.mode == "handoff_in":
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
		if !m.anyOnline() {
			return dimStyle.Render(trunc(m.l.T("node offline"), w))
		}
		return dimStyle.Width(w).Render(m.l.T("no instances"))
	}
	var lines []string
	selLine := 0
	for _, r := range m.rows {
		if r.header != "" {
			if r.offline {
				lines = append(lines, dimStyle.Render(trunc(" "+dot(state.NodeOffline)+" "+r.header, w)))
			} else {
				lines = append(lines, headerStyle.Render(trunc("▾ "+r.header, w)))
			}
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
		prefix := " "
		if m.marked[r.id] {
			prefix = "✓"
		}
		line := prefix + dot(in.State.Status) + " " + trunc(label+meta, w-3)
		if r.id == m.sel {
			selLine = len(lines)
			line = selStyle.Width(w).Render(line)
		}
		lines = append(lines, line)
	}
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
