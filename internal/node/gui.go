package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/gui"
	"github.com/twisker/tenrein/internal/host"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/state"
)

// guiLoop discovers GUI harness windows via `tenrein-gui-helper` (FR-GUI-01..04).
// Silent no-op when disabled or when the helper binary is not installed.
func (n *Node) guiLoop(ctx context.Context) {
	if n.cfg.GUI.Enabled != nil && !*n.cfg.GUI.Enabled {
		return
	}
	bin, err := gui.FindHelper(n.cfg.GUI.HelperPath)
	if err != nil {
		return
	}
	hc := gui.NewClient(bin)
	defer hc.Close()
	n.mu.Lock()
	n.guiHelper = hc
	n.mu.Unlock()

	vision := gui.NewVisionClassifier(n.cfg.GUI)
	poll := time.Duration(n.cfg.GUI.PollSeconds) * time.Second
	if poll < 2*time.Second {
		poll = 5 * time.Second
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	n.pollGUI(ctx, hc, vision)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.pollGUI(ctx, hc, vision)
		}
	}
}

func guiInstanceID(winID string) string {
	sum := sha256.Sum256([]byte("gui:" + winID))
	return "gui-" + hex.EncodeToString(sum[:])[:6]
}

func (n *Node) pollGUI(ctx context.Context, hc *gui.Client, vision *gui.VisionClassifier) {
	lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	wins, err := hc.ListWindows(lctx)
	cancel()
	if err != nil {
		return
	}
	now := time.Now()
	seen := map[string]bool{}
	for _, w := range wins {
		pack := n.reg.ForWindow(w.Process, w.AppID, w.Title)
		if pack == nil {
			continue
		}
		id := guiInstanceID(w.WindowID)
		seen[id] = true

		proj := strings.TrimSpace(w.Title)
		if proj == "" {
			proj = w.Process
		}
		if r := []rune(proj); len(r) > 40 {
			proj = string(r[:37]) + "..."
		}

		caps := []string{proto.CapRead}
		if n.cfg.GUI.Interactive == nil || *n.cfg.GUI.Interactive {
			caps = []string{proto.CapRead, proto.CapInput, proto.CapApprove, proto.CapInterrupt}
		}
		winCopy := w
		n.upsert(id, func() *inst {
			return &inst{
				fuser:     state.NewFuser(0),
				pack:      pack,
				guiWin:    &winCopy,
				lastEvent: now,
				Instance: proto.Instance{
					ID:           id,
					NodeID:       n.info.ID,
					NodeName:     n.info.Name,
					Harness:      pack.ID,
					Kind:         proto.KindGUI,
					Adapter:      pack.ID,
					AttachLevel:  proto.AttachGUI,
					PID:          w.PID,
					Project:      proj,
					StartedAt:    now,
					Capabilities: caps,
					State:        proto.StateInfo{Status: state.Unknown, Since: now},
				},
			}
		}, func(in *inst) {
			in.guiWin = &winCopy
			in.PID = w.PID
			in.Project = proj
			in.Capabilities = caps
		})

		actx, acancel := context.WithTimeout(ctx, 3*time.Second)
		ax, aerr := hc.AXText(actx, w)
		acancel()

		text := ""
		if aerr == nil && ax != nil {
			text = ax.Text
			n.mu.Lock()
			if in, ok := n.insts[id]; ok {
				in.guiAXText = text
			}
			n.mu.Unlock()
		}

		matched := false
		if text != "" {
			sum := host.Summarize(text, pack)
			if m, ok := pack.Evaluate(text); ok {
				matched = true
				n.apply(id, state.Report{
					Status:  m.State,
					Source:  state.SrcGUI,
					Reason:  fmt.Sprintf("gui ax rule #%d", m.Rule),
					At:      now,
					Extract: m.Extract,
				}, sum)
			} else if sum != "" {
				n.apply(id, state.Report{Status: state.Unknown, Source: state.SrcGUI, At: now}, sum)
			}
		}

		// Optional vision-model fallback when AX rules cannot decide (FR-GUI-03).
		if !matched && vision != nil && vision.Enabled() {
			sctx, scancel := context.WithTimeout(ctx, 5*time.Second)
			shot, serr := hc.Screenshot(sctx, w)
			scancel()
			if serr == nil && shot != nil && shot.DataBase64 != "" {
				vctx, vcancel := context.WithTimeout(ctx, 15*time.Second)
				st, sum, called, verr := vision.Classify(vctx, w.WindowID, shot.MIME, shot.DataBase64)
				vcancel()
				if called && verr == nil && st != state.Unknown {
					n.apply(id, state.Report{
						Status: st,
						Source: state.SrcGUI,
						Reason: "gui vision fallback",
						At:     time.Now(),
					}, sum)
				}
			}
		}
	}

	// Mark disappeared GUI windows as STOPPED.
	var gone []string
	n.mu.Lock()
	for id, in := range n.insts {
		if in.guiWin != nil && !seen[id] && in.State.Status != state.Stopped {
			gone = append(gone, id)
		}
	}
	n.mu.Unlock()
	for _, id := range gone {
		n.apply(id, state.Report{Status: state.Stopped, Source: state.SrcProcess, Reason: "window closed", At: now}, "")
	}
}

func (n *Node) guiSnapshot(ctx context.Context, in *inst) (*proto.Snapshot, *proto.Error) {
	n.mu.Lock()
	hc := n.guiHelper
	w := in.guiWin
	axText := in.guiAXText
	n.mu.Unlock()
	if hc == nil || w == nil {
		return nil, proto.Errf(proto.CodeUnavailable, "gui helper unavailable")
	}
	snap := &proto.Snapshot{Screen: axText, At: time.Now()}
	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	shot, err := hc.Screenshot(sctx, *w)
	cancel()
	if err == nil && shot != nil {
		snap.ImageMIME = shot.MIME
		snap.ImageBase64 = shot.DataBase64
		snap.Cols = shot.Width
		snap.Rows = shot.Height
	}
	return snap, nil
}

// guiAct performs an interactive GUI action via tenrein-gui-helper (FR-GUI-05, S7).
func (n *Node) guiAct(ctx context.Context, in *inst, pack *rulepack.Pack, verb string, p proto.SendParams) *proto.Error {
	n.mu.Lock()
	hc := n.guiHelper
	w := in.guiWin
	n.mu.Unlock()
	if hc == nil || w == nil {
		return proto.Errf(proto.CodeUnavailable, "gui helper unavailable")
	}
	if n.cfg.GUI.Interactive != nil && !*n.cfg.GUI.Interactive {
		return proto.Errf(proto.CodeUnsupported, "GUI interactive mode is disabled in config ([gui] interactive = false)")
	}
	act, hasAct := packAction(pack, verb)
	switch verb {
	case "send":
		if p.Text == "" {
			return proto.Errf(proto.CodeInvalidParams, "empty text")
		}
		submit := p.Submit == nil || *p.Submit
		if err := hc.TypeText(ctx, *w, p.Text, submit, act.Input); err != nil {
			return proto.Errf(proto.CodeUnavailable, "gui type_text: %v", err)
		}
		return nil
	case "continue":
		txt := act.Text
		if txt == "" {
			txt = "continue"
		}
		if err := hc.TypeText(ctx, *w, txt, true, act.Input); err != nil {
			return proto.Errf(proto.CodeUnavailable, "gui continue: %v", err)
		}
		return nil
	case "approve", "deny", "interrupt":
		if hasAct && (len(act.Button) > 0 || act.ClickRel != nil) {
			if _, err := hc.ClickButton(ctx, *w, act.Button, act.ClickRel); err == nil {
				return nil
			}
		}
		if hasAct && len(act.Keys) > 0 {
			if err := hc.PressKeys(ctx, *w, act.Keys); err == nil {
				return nil
			}
		}
		return proto.Errf(proto.CodeUnavailable, "gui %s failed: button not found and key fallback unavailable", verb)
	}
	return proto.Errf(proto.CodeUnsupported, "unsupported GUI verb %q", verb)
}
