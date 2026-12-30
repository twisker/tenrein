package cli

import (
	"fmt"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func batchCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "batch", Short: "Run an action across multiple instances at once (FR-ACT-07)"}

	runBatch := func(verb, text string, ids []string, allStatus state.Status, nodeFilter string, force bool) error {
		ctx, cancel := ctxTimeout()
		defer cancel()
		pool := client.NewPool()

		type target struct {
			c  *client.Client
			in proto.Instance
		}
		var targets []target
		if len(ids) > 0 {
			for _, id := range ids {
				c, in, err := pool.Resolve(ctx, id)
				if err != nil {
					return err
				}
				targets = append(targets, target{c, in})
			}
		} else {
			res, err := pool.ListAll(ctx)
			if err != nil {
				return err
			}
			for _, in := range res.Instances {
				if nodeFilter != "" && !strings.EqualFold(in.NodeName, nodeFilter) && in.NodeID != nodeFilter {
					continue
				}
				if allStatus != "" && in.State.Status != allStatus {
					continue
				}
				c, _, err := pool.Resolve(ctx, in.ID)
				if err != nil {
					continue
				}
				targets = append(targets, target{c, in})
			}
		}

		if len(targets) == 0 {
			fmt.Println("no matching instances")
			return nil
		}

		type item struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			OK    bool   `json:"ok"`
			Error string `json:"error,omitempty"`
		}
		results := make([]item, len(targets))
		var wg sync.WaitGroup
		for i, t := range targets {
			wg.Add(1)
			go func(idx int, t target) {
				defer wg.Done()
				p := proto.SendParams{
					IDParams: proto.IDParams{ID: t.in.ID, Rev: t.in.State.Rev, Force: force},
					Text:     text,
				}
				if verb == "send" {
					p.Rev = 0
				}
				var res proto.ActionResult
				err := t.c.Call(ctx, "action."+verb, p, &res)
				it := item{ID: t.in.ID, Name: t.in.DisplayName(), OK: err == nil}
				if err != nil {
					it.Error = err.Error()
				}
				results[idx] = it
			}(i, t)
		}
		wg.Wait()

		if jsonOut {
			printJSON(results)
			return nil
		}
		okCount := 0
		for _, r := range results {
			if r.OK {
				okCount++
				fmt.Printf("✓ %s (%s): %s ok\n", r.Name, r.ID, verb)
			} else {
				fmt.Printf("✗ %s (%s): %s\n", r.Name, r.ID, r.Error)
			}
		}
		fmt.Printf("%d/%d succeeded\n", okCount, len(results))
		return nil
	}

	var allWaiting, force bool
	var nodeFilter string
	approve := &cobra.Command{
		Use:   "approve [id...]",
		Short: "Approve multiple instances (or --all-waiting)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && !allWaiting {
				return fmt.Errorf("specify instance IDs or pass --all-waiting")
			}
			return runBatch("approve", "", args, state.WaitingApproval, nodeFilter, force)
		},
	}
	approve.Flags().BoolVar(&allWaiting, "all-waiting", false, "approve all instances currently in WAITING_APPROVAL")
	approve.Flags().StringVar(&nodeFilter, "node", "", "limit to a specific node")
	approve.Flags().BoolVar(&force, "force", false, "act even if local user is typing")

	var denyAll, denyForce bool
	var denyNode string
	deny := &cobra.Command{
		Use:   "deny [id...]",
		Short: "Deny multiple instances (or --all-waiting)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && !denyAll {
				return fmt.Errorf("specify instance IDs or pass --all-waiting")
			}
			return runBatch("deny", "", args, state.WaitingApproval, denyNode, denyForce)
		},
	}
	deny.Flags().BoolVar(&denyAll, "all-waiting", false, "deny all instances currently in WAITING_APPROVAL")
	deny.Flags().StringVar(&denyNode, "node", "", "limit to a specific node")
	deny.Flags().BoolVar(&denyForce, "force", false, "act even if local user is typing")

	var sendText, sendNode string
	var allIdle, sendForce bool
	send := &cobra.Command{
		Use:   "send --text <msg> [id...]",
		Short: "Send the same message to multiple instances (or --all-idle)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if sendText == "" {
				return fmt.Errorf("--text is required")
			}
			if len(args) == 0 && !allIdle {
				return fmt.Errorf("specify instance IDs or pass --all-idle")
			}
			return runBatch("send", sendText, args, state.IdleDone, sendNode, sendForce)
		},
	}
	send.Flags().StringVarP(&sendText, "text", "m", "", "message text to send")
	send.Flags().BoolVar(&allIdle, "all-idle", false, "send to all instances currently in IDLE_DONE")
	send.Flags().StringVar(&sendNode, "node", "", "limit to a specific node")
	send.Flags().BoolVar(&sendForce, "force", false, "act even if local user is typing")

	cmd.AddCommand(approve, deny, send)
	return cmd
}
