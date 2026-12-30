package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
)

func handoffCmd() *cobra.Command {
	var target, acct string
	var edit, previewOnly, yes bool
	cmd := &cobra.Command{
		Use:   "handoff <id> --to <target-harness>",
		Short: "Generate a handoff bundle (task.md, git.txt, context.json) and continue with another harness (S4)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if target == "" {
				return fmt.Errorf("--to <target-harness> is required (e.g. --to codex)")
			}
			ctx, cancel := ctxTimeout()
			defer cancel()
			c, in, err := client.NewPool().Resolve(ctx, args[0])
			if err != nil {
				return err
			}

			var bundle proto.HandoffBundle
			if err := c.Call(ctx, "handoff.preview", proto.HandoffPreviewParams{
				ID:            in.ID,
				TargetHarness: target,
			}, &bundle); err != nil {
				return err
			}

			if previewOnly {
				if jsonOut {
					printJSON(bundle)
					return nil
				}
				fmt.Println(bundle.TaskMD)
				return nil
			}

			taskMD := bundle.TaskMD
			if edit {
				edited, err := editInEditor(taskMD)
				if err != nil {
					return err
				}
				taskMD = edited
			}

			if !yes {
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("handoff needs confirmation: pass --yes")
				}
				fmt.Println(strings.Repeat("─", 60))
				fmt.Println(taskMD)
				fmt.Println(strings.Repeat("─", 60))
				fmt.Printf("Launch %s in %s on node %s with this handoff? [y/N] ", target, in.Cwd, in.NodeName)
				var a string
				_, _ = fmt.Scanln(&a)
				if !strings.EqualFold(strings.TrimSpace(a), "y") {
					return fmt.Errorf("aborted")
				}
			}

			var res proto.HandoffResult
			if err := c.Call(ctx, "handoff.execute", proto.HandoffExecuteParams{
				ID:            in.ID,
				TargetHarness: target,
				Account:       acct,
				TaskMD:        taskMD,
				Confirm:       true,
			}, &res); err != nil {
				return err
			}
			if jsonOut {
				printJSON(res)
				return nil
			}
			fmt.Printf("✓ handoff started: %s on %s [%s]\n", res.TargetHarness, in.NodeName, res.NewInstanceID)
			fmt.Printf("  bundle: %s\n", res.BundleDir)
			fmt.Printf("  attach: tenrein attach %s\n", res.NewInstanceID)
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "to", "", "target harness command (e.g. codex, claude, gemini)")
	cmd.Flags().StringVar(&acct, "account", "", "optional account profile on the target node")
	cmd.Flags().BoolVar(&edit, "edit", false, "edit task.md in $EDITOR before executing")
	cmd.Flags().BoolVar(&previewOnly, "preview", false, "only print the generated task.md without launching")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip confirmation prompt")
	return cmd
}

func editInEditor(initial string) (string, error) {
	f, err := os.CreateTemp("", "tenrein-handoff-*.md")
	if err != nil {
		return "", err
	}
	path := f.Name()
	defer os.Remove(path)
	_, _ = f.WriteString(initial)
	_ = f.Close()

	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
	}
	parts := strings.Fields(ed)
	c := exec.Command(parts[0], append(parts[1:], path)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
