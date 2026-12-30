package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
)

func launchCmd() *cobra.Command {
	var (
		nodeName  string
		dir       string
		account   string
		protocol  string
		prompt    string
		createDir bool
		yes       bool
	)

	cmd := &cobra.Command{
		Use:   "launch <harness> [-- extra-args...]",
		Short: "Remotely launch a new hosted AI harness on the local or any online remote node (G10)",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			harness := args[0]
			extra := args[1:]
			if !yes {
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("remote launch needs confirmation: pass --yes")
				}
				target := nodeName
				if target == "" {
					target = "local node"
				}
				fmt.Printf("Launch %q on %s (dir=%s)? [y/N] ", harness, target, orDash(dir))
				var a string
				_, _ = fmt.Scanln(&a)
				if !strings.EqualFold(strings.TrimSpace(a), "y") {
					return fmt.Errorf("aborted")
				}
			}

			ctx, cancel := ctxTimeout()
			defer cancel()

			var cli *client.Client
			if nodeName == "" {
				cli = client.Local()
			} else {
				pool := client.NewPool()
				c, err := pool.NodeClient(ctx, nodeName)
				if err != nil {
					return err
				}
				cli = c
			}

			var res proto.LaunchResult
			if err := cli.Call(ctx, "instance.launch", proto.LaunchParams{
				Harness:   harness,
				Dir:       dir,
				Account:   account,
				Protocol:  protocol,
				Prompt:    prompt,
				Args:      extra,
				CreateDir: createDir,
				Confirm:   true,
			}, &res); err != nil {
				return err
			}
			if jsonOut {
				printJSON(res)
				return nil
			}
			fmt.Printf("✓ Launched %s on %s (id: %s, dir: %s, protocol: %s)\n", res.Harness, res.Node, res.InstanceID, res.Cwd, res.Protocol)
			return nil
		},
	}

	cmd.Flags().StringVar(&nodeName, "node", "", "target node name or ID (default: local node)")
	cmd.Flags().StringVarP(&dir, "dir", "d", "", "working directory on the target machine")
	cmd.Flags().StringVar(&account, "account", "", "account profile name on the target machine")
	cmd.Flags().StringVar(&protocol, "protocol", "pty", "host mode: pty | acp | claude-json | codex-json")
	cmd.Flags().StringVar(&prompt, "prompt", "", "optional initial prompt injected after startup")
	cmd.Flags().BoolVar(&createDir, "create-dir", false, "create working directory if missing")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	return cmd
}
