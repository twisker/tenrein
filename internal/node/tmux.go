package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/host"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/state"
)

// tmuxLoop discovers existing tmux panes running recognised CLI harnesses
// that were NOT already launched through TenRein's shim/host (FR-ADP-05).
func (n *Node) tmuxLoop(ctx context.Context) {
	if n.cfg.Node.Tmux != nil && !*n.cfg.Node.Tmux {
		return
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		return
	}
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	n.scanTmux(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.scanTmux(ctx)
		}
	}
}

type tmuxPane struct {
	target string
	pid    int
	cmd    string
	cwd    string
	title  string
}

func listTmuxPanes(ctx context.Context) ([]tmuxPane, error) {
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(tctx, "tmux", "list-panes", "-a", "-F", "#{session_name}:#{window_index}.#{pane_index}\t#{pane_pid}\t#{pane_current_command}\t#{pane_current_path}\t#{pane_title}").Output()
	if err != nil {
		return nil, err
	}
	var panes []tmuxPane
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 4 {
			continue
		}
		pid, _ := strconv.Atoi(parts[1])
		title := ""
		if len(parts) >= 5 {
			title = parts[4]
		}
		panes = append(panes, tmuxPane{
			target: parts[0],
			pid:    pid,
			cmd:    parts[2],
			cwd:    parts[3],
			title:  title,
		})
	}
	return panes, nil
}

func tmuxInstanceID(target string) string {
	sum := sha256.Sum256([]byte("tmux:" + target))
	return "tm" + hex.EncodeToString(sum[:])[:6]
}

func (n *Node) scanTmux(ctx context.Context) {
	panes, err := listTmuxPanes(ctx)
	if err != nil {
		return
	}
	// Collect PIDs already hosted by TenRein so we don't duplicate them.
	hostedPIDs := map[int]bool{}
	n.mu.Lock()
	for _, in := range n.insts {
		if in.sock != "" && in.PID > 0 {
			hostedPIDs[in.PID] = true
		}
	}
	n.mu.Unlock()

	seen := map[string]bool{}
	for _, p := range panes {
		if hostedPIDs[p.pid] {
			continue
		}
		pack := n.reg.ForCommand(p.cmd)
		if pack == nil || pack.ID == rulepack.GenericID {
			continue // only adopt panes running a recognised harness
		}
		id := tmuxInstanceID(p.target)
		seen[id] = true

		screen, err := captureTmuxPane(ctx, p.target, 50)
		if err != nil {
			continue
		}
		now := time.Now()
		n.upsert(id, func() *inst {
			return &inst{
				fuser:      state.NewFuser(0),
				pack:       pack,
				tmuxTarget: p.target,
				lastEvent:  now,
				Instance: proto.Instance{
					ID:           id,
					NodeID:       n.info.ID,
					NodeName:     n.info.Name,
					Harness:      p.cmd,
					Kind:         proto.KindCLI,
					Adapter:      pack.ID,
					AttachLevel:  proto.AttachHost,
					PID:          p.pid,
					Cwd:          p.cwd,
					Project:      filepath.Base(p.cwd),
					GitBranch:    gitBranch(p.cwd),
					StartedAt:    now,
					Capabilities: []string{proto.CapRead, proto.CapInput, proto.CapApprove, proto.CapInterrupt},
					State:        proto.StateInfo{Status: state.Unknown, Since: now},
				},
			}
		}, func(in *inst) {
			in.tmuxTarget = p.target
			in.PID = p.pid
			in.Cwd = p.cwd
			in.Project = filepath.Base(p.cwd)
		})

		sum := host.Summarize(screen, pack)
		if m, ok := pack.Evaluate(screen); ok {
			n.apply(id, state.Report{
				Status:  m.State,
				Source:  state.SrcScreen,
				Reason:  fmt.Sprintf("tmux %s rule #%d", p.target, m.Rule),
				At:      now,
				Extract: m.Extract,
			}, sum)
		} else if sum != "" {
			n.apply(id, state.Report{Status: state.Unknown, Source: state.SrcScreen, At: now}, sum)
		}
	}

	// Mark disappeared tmux panes as STOPPED.
	var gone []string
	n.mu.Lock()
	for id, in := range n.insts {
		if in.tmuxTarget != "" && !seen[id] && in.State.Status != state.Stopped {
			gone = append(gone, id)
		}
	}
	n.mu.Unlock()
	for _, id := range gone {
		n.apply(id, state.Report{Status: state.Stopped, Source: state.SrcProcess, Reason: "tmux pane closed", At: time.Now()}, "")
	}
}

func captureTmuxPane(ctx context.Context, target string, lines int) (string, error) {
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	args := []string{"capture-pane", "-t", target, "-p"}
	if lines > 0 {
		args = append(args, "-S", fmt.Sprintf("-%d", lines))
	}
	out, err := exec.CommandContext(tctx, "tmux", args...).Output()
	return strings.TrimRight(string(out), "\n"), err
}

func sendTmuxInput(ctx context.Context, target string, req proto.InputRequest) error {
	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if req.Text != "" {
		if err := exec.CommandContext(tctx, "tmux", "send-keys", "-t", target, "-l", req.Text).Run(); err != nil {
			return err
		}
	}
	for _, k := range req.Keys {
		tk := mapTmuxKey(k)
		if err := exec.CommandContext(tctx, "tmux", "send-keys", "-t", target, tk).Run(); err != nil {
			return err
		}
	}
	if req.Submit {
		if err := exec.CommandContext(tctx, "tmux", "send-keys", "-t", target, "Enter").Run(); err != nil {
			return err
		}
	}
	return nil
}

func mapTmuxKey(k string) string {
	switch strings.ToLower(k) {
	case "enter", "return":
		return "Enter"
	case "escape", "esc":
		return "Escape"
	case "ctrl-c", "c-c":
		return "C-c"
	case "ctrl-d", "c-d":
		return "C-d"
	case "tab":
		return "Tab"
	case "shift-tab":
		return "BTab"
	case "space":
		return "Space"
	case "up":
		return "Up"
	case "down":
		return "Down"
	case "left":
		return "Left"
	case "right":
		return "Right"
	}
	return k
}
