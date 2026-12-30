package cli

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func ctxTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// Ago renders a compact relative duration.
func Ago(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func instanceCmds() []*cobra.Command {
	ls := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "List instances across all nodes (needs-me first)",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			pool := client.NewPool()
			res, err := pool.ListAll(ctx)
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(res.Instances)
				return nil
			}
			var offline []*client.NodeTarget
			for _, t := range res.Nodes {
				if !t.Online {
					offline = append(offline, t)
				}
			}
			if len(res.Instances) == 0 && len(offline) == 0 {
				fmt.Println("no instances")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "  ID\tNAME\tSTATE\tFOR\tLVL\tSUMMARY")
			for _, in := range res.Instances {
				sum := in.State.Summary
				if r := []rune(sum); len(r) > 60 {
					sum = string(r[:57]) + "..."
				}
				fmt.Fprintf(tw, "%s %s\t%s\t%s\t%s\t%s\t%s\n", in.State.Status.Emoji(), in.ID, in.DisplayName(), in.State.Status, Ago(in.State.Since), in.AttachLevel, sum)
			}
			for _, t := range offline {
				fmt.Fprintf(tw, "%s -\t%s\t%s\t%s\t-\t%s\n", state.NodeOffline.Emoji(), t.Name, state.NodeOffline, Ago(t.LastSeen), errOr(t.Err))
			}
			return tw.Flush()
		},
	}

	var lines int
	var saveShot string
	show := &cobra.Command{
		Use:   "show <id>",
		Short: "Show an instance: metadata, state and current screen",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			c, in, err := client.NewPool().Resolve(ctx, args[0])
			if err != nil {
				return err
			}
			var snap *proto.Snapshot
			var s proto.Snapshot
			if err := c.Call(ctx, "instance.snapshot", proto.SnapshotParams{ID: in.ID, Lines: lines}, &s); err == nil {
				snap = &s
			}
			if jsonOut {
				printJSON(map[string]any{"instance": in, "snapshot": snap})
				return nil
			}
			fmt.Printf("%s %s  [%s]\n", in.State.Status.Emoji(), in.DisplayName(), in.ID)
			fmt.Printf("  state:    %s for %s (via %s: %s)  rev %d\n", in.State.Status, Ago(in.State.Since), in.State.Source, in.State.Reason, in.State.Rev)
			if v := in.State.Extract["reset_at"]; v != "" {
				fmt.Printf("  resets:   %s\n", v)
			}
			fmt.Printf("  cwd:      %s", in.Cwd)
			if in.GitBranch != "" {
				fmt.Printf("  (%s)", in.GitBranch)
			}
			fmt.Printf("\n  adapter:  %s  attach level %s  caps %s\n", in.Adapter, in.AttachLevel, strings.Join(in.Capabilities, ","))
			fmt.Printf("  started:  %s ago  pid %d\n", Ago(in.StartedAt), in.PID)
			if in.State.Summary != "" {
				fmt.Printf("  summary:  %s\n", in.State.Summary)
			}
			if snap != nil {
				if snap.ImageBase64 != "" {
					if saveShot != "" {
						if imgBytes, err := base64.StdEncoding.DecodeString(snap.ImageBase64); err == nil {
							if err := os.WriteFile(saveShot, imgBytes, 0o600); err == nil {
								fmt.Printf("  screenshot saved: %s (%dx%d)\n", saveShot, snap.Cols, snap.Rows)
							}
						}
					} else {
						fmt.Printf("  screenshot: available (%dx%d %s; pass --save-screenshot out.png or view in web UI)\n", snap.Cols, snap.Rows, snap.ImageMIME)
					}
				}
				if snap.Screen != "" || len(snap.Lines) > 0 {
					w := snap.Cols
					if w <= 0 {
						w = 80
					}
					if tw, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && tw < w {
						w = tw
					}
					bar := strings.Repeat("─", max(10, w))
					fmt.Println(bar)
					for _, l := range snap.Lines {
						fmt.Println(l)
					}
					fmt.Println(snap.Screen)
					fmt.Println(bar)
				}
			}
			return nil
		},
	}
	show.Flags().IntVarP(&lines, "lines", "n", 0, "also print N scrollback lines")
	show.Flags().StringVar(&saveShot, "save-screenshot", "", "save GUI window screenshot to a PNG file")

	var noSubmit, force bool
	send := &cobra.Command{
		Use:   "send <id> <text...>",
		Short: "Send a message (text + Enter) to an instance",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			submit := !noSubmit
			p := proto.SendParams{IDParams: proto.IDParams{ID: args[0], Force: force}, Text: strings.Join(args[1:], " "), Submit: &submit}
			return doAction("send", p)
		},
	}
	send.Flags().BoolVar(&noSubmit, "no-submit", false, "type the text without pressing Enter")
	send.Flags().BoolVar(&force, "force", false, "send even if the local user is typing")

	var rev uint64
	mk := func(verb, short string) *cobra.Command {
		c := &cobra.Command{
			Use:   verb + " <id>",
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return doAction(verb, proto.SendParams{IDParams: proto.IDParams{ID: args[0], Rev: rev, Force: force}})
			},
		}
		c.Flags().Uint64Var(&rev, "rev", 0, "only act if the state revision still matches")
		c.Flags().BoolVar(&force, "force", false, "act even if the local user is typing")
		return c
	}
	approve := mk("approve", "Approve the pending permission request")
	deny := mk("deny", "Deny the pending permission request")
	cont := mk("continue", "Send the adapter's continue command")

	var yes bool
	interrupt := &cobra.Command{
		Use:   "interrupt <id>",
		Short: "Interrupt the instance (Esc / Ctrl-C per adapter); asks for confirmation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes {
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("interrupt needs confirmation: pass --yes")
				}
				fmt.Printf("Interrupt %s? [y/N] ", args[0])
				var a string
				fmt.Scanln(&a)
				if !strings.EqualFold(strings.TrimSpace(a), "y") {
					return fmt.Errorf("aborted")
				}
			}
			return doAction("interrupt", proto.SendParams{IDParams: proto.IDParams{ID: args[0], Confirm: true, Force: true}})
		},
	}
	interrupt.Flags().BoolVarP(&yes, "yes", "y", false, "skip the confirmation prompt")

	var ro bool
	attach := &cobra.Command{
		Use:   "attach <id>",
		Short: "Attach to an instance's live terminal (Ctrl-] to detach)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAttach(args[0], ro)
		},
	}
	attach.Flags().BoolVar(&ro, "read-only", false, "watch without sending input")

	watch := &cobra.Command{
		Use:   "watch",
		Short: "Stream instance state changes across all nodes",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := signalContext()
			defer cancel()
			pool := client.NewPool()
			targets := pool.Targets()
			evCh := make(chan proto.InstanceEvent, 256)
			var wg sync.WaitGroup
			var anySub bool
			var mu sync.Mutex
			for _, t := range targets {
				c, err := pool.ConnectTarget(ctx, t)
				if err != nil {
					continue
				}
				sub, err := c.Subscribe(ctx)
				if err != nil {
					continue
				}
				mu.Lock()
				anySub = true
				mu.Unlock()
				for _, in := range sub.Initial {
					cp := in
					evCh <- proto.InstanceEvent{Type: "upsert", Instance: &cp}
				}
				wg.Add(1)
				go func(s *client.Subscription) {
					defer wg.Done()
					defer s.Close()
					for ev := range s.Events {
						select {
						case evCh <- ev:
						case <-ctx.Done():
							return
						}
					}
				}(sub)
			}
			if !anySub {
				return client.ErrNodeDown
			}
			go func() {
				wg.Wait()
				close(evCh)
			}()
			last := map[string]state.Status{}
			for ev := range evCh {
				if jsonOut {
					printJSON(ev)
					continue
				}
				if ev.Type == "remove" {
					fmt.Printf("%s ✕ removed %s\n", time.Now().Format("15:04:05"), ev.ID)
					delete(last, ev.ID)
					continue
				}
				in := ev.Instance
				if in == nil {
					continue
				}
				if last[in.ID] == in.State.Status {
					continue
				}
				last[in.ID] = in.State.Status
				fmt.Printf("%s %s %-17s %s  (%s)\n", time.Now().Format("15:04:05"), in.State.Status.Emoji(), in.State.Status, in.DisplayName(), in.State.Reason)
			}
			return nil
		},
	}

	var limit int
	history := &cobra.Command{
		Use:   "history <id>",
		Short: "Show an instance's state history",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			c, in, err := client.NewPool().Resolve(ctx, args[0])
			if err != nil {
				return err
			}
			var h []proto.HistoryEntry
			if err := c.Call(ctx, "instance.history", proto.HistoryParams{ID: in.ID, Limit: limit}, &h); err != nil {
				return err
			}
			if jsonOut {
				printJSON(h)
				return nil
			}
			for _, e := range h {
				fmt.Printf("%s %s %-17s %-7s %s\n", e.At.Format("01-02 15:04:05"), e.Status.Emoji(), e.Status, e.Source, e.Reason)
			}
			return nil
		},
	}
	history.Flags().IntVarP(&limit, "limit", "n", 50, "number of entries")

	return []*cobra.Command{ls, show, send, approve, deny, cont, interrupt, attach, watch, history}
}

func doAction(verb string, p proto.SendParams) error {
	ctx, cancel := ctxTimeout()
	defer cancel()
	c, in, err := client.NewPool().Resolve(ctx, p.ID)
	if err != nil {
		return err
	}
	p.ID = in.ID
	var res proto.ActionResult
	if err := c.Call(ctx, "action."+verb, p, &res); err != nil {
		return err
	}
	if jsonOut {
		printJSON(res)
		return nil
	}
	msg := fmt.Sprintf("%s: %s ok", in.DisplayName(), verb)
	if res.Queued {
		msg += " (queued while the local user was typing)"
	}
	fmt.Println(msg)
	return nil
}

func auditCmd() *cobra.Command {
	var limit int
	var nodeName string
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Show a node's append-only audit log",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			c, err := client.NewPool().NodeClient(ctx, nodeName)
			if err != nil {
				return err
			}
			var a []proto.AuditEntry
			if err := c.Call(ctx, "audit.query", proto.AuditParams{Limit: limit}, &a); err != nil {
				return err
			}
			if jsonOut {
				printJSON(a)
				return nil
			}
			for _, e := range a {
				line := fmt.Sprintf("%s %-8s %-10s %-10s %s", e.At.Format("01-02 15:04:05"), e.CertID, e.Verb, e.Target, e.Result)
				if e.Args != "" {
					line += " " + e.Args
				}
				if e.Error != "" {
					line += " — " + e.Error
				}
				fmt.Println(line)
			}
			return nil
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 50, "number of entries")
	cmd.Flags().StringVar(&nodeName, "node", "", "target node name or ID (default: local node)")
	return cmd
}
