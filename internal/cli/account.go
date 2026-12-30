package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/account"
	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/shim"
)

const complianceNotice = "Note: Account switching is strictly manual and user-confirmed. Please make sure your usage complies with the Terms of Service of your AI harness and model providers."

func accountCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "account", Short: "Manage local per-harness account profiles (credentials never leave the node)"}

	var addName, addEnv string
	var noLogin bool
	addCmd := &cobra.Command{
		Use:   "add <harness> --name <profile>",
		Short: "Create an isolated account profile and optionally run local login",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if addName == "" {
				return fmt.Errorf("--name is required")
			}
			harness := strings.ToLower(args[0])
			reg := rulepack.NewRegistry(paths.Adapters())
			pack := reg.ForCommand(harness)
			envVar := addEnv
			if envVar == "" {
				envVar = pack.Account.Env
			}
			st, err := account.Open(paths.AccountsFile())
			if err != nil {
				return err
			}
			prof, err := st.Add(pack.ID, addName, envVar)
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(prof)
				return nil
			}
			fmt.Printf("profile %s/%s created (dir: %s", prof.Harness, prof.Name, prof.Dir)
			if envVar != "" {
				fmt.Printf(", env: %s", envVar)
			}
			fmt.Println(")")

			if noLogin {
				return nil
			}
			// Launch local login with the isolated config dir (FR-ACCT-02).
			real, err := shim.FindReal(harness, paths.ShimDir())
			if err != nil {
				fmt.Printf("real %s binary not found in PATH yet; log in later with:\n", harness)
				if envVar != "" {
					fmt.Printf("  %s=%q %s\n", envVar, prof.Dir, harness)
				}
				return nil
			}
			fmt.Printf("Launching local %s with isolated config so you can sign in (exit when done)...\n", harness)
			argv := shim.Command(real, nil)
			c := exec.Command(argv[0], argv[1:]...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			env := os.Environ()
			for k, v := range prof.Env {
				env = append(env, k+"="+v)
			}
			c.Env = env
			return c.Run()
		},
	}
	addCmd.Flags().StringVar(&addName, "name", "", "profile name (e.g. work, personal)")
	addCmd.Flags().StringVar(&addEnv, "env", "", "override isolation environment variable (default: from rule pack)")
	addCmd.Flags().BoolVar(&noLogin, "no-login", false, "only create the profile directory without launching login")

	var nodeName string
	listCmd := &cobra.Command{
		Use:   "list [harness]",
		Short: "List account profiles and quota availability (recommended first)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			harness := ""
			if len(args) == 1 {
				harness = args[0]
			}
			var list []proto.Profile
			if nodeName != "" {
				ctx, cancel := ctxTimeout()
				defer cancel()
				c, err := client.NewPool().NodeClient(ctx, nodeName)
				if err != nil {
					return err
				}
				if err := c.Call(ctx, "account.list", proto.AccountListParams{Harness: harness}, &list); err != nil {
					return err
				}
			} else {
				// Prefer running local node if alive; otherwise read local accounts.json directly.
				c := client.Local()
				if c.Alive() {
					ctx, cancel := ctxTimeout()
					defer cancel()
					if err := c.Call(ctx, "account.list", proto.AccountListParams{Harness: harness}, &list); err != nil {
						return err
					}
				} else {
					st, err := account.Open(paths.AccountsFile())
					if err != nil {
						return err
					}
					list = st.List(harness)
				}
			}
			if jsonOut {
				printJSON(list)
				return nil
			}
			if len(list) == 0 {
				fmt.Println("no account profiles (add one with `tenrein account add <harness> --name <n>`)")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "HARNESS\tPROFILE\tSTATUS\tLAST BLOCK\tRESETS\tDIR")
			for _, p := range list {
				st := "available"
				if !p.Available {
					st = "quota-blocked"
				}
				blk := "-"
				if p.LastQuotaBlockAt != nil {
					blk = Ago(*p.LastQuotaBlockAt) + " ago"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", p.Harness, p.Name, st, blk, orDash(p.ResetAt), p.Dir)
			}
			return tw.Flush()
		},
	}
	listCmd.Flags().StringVar(&nodeName, "node", "", "query profiles on a specific remote node")

	var purge bool
	rmCmd := &cobra.Command{
		Use:   "remove <harness> <name>",
		Short: "Remove an account profile (keeps credential files unless --purge)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := account.Open(paths.AccountsFile())
			if err != nil {
				return err
			}
			if err := st.Remove(args[0], args[1], purge); err != nil {
				return err
			}
			fmt.Printf("removed profile %s/%s\n", args[0], args[1])
			return nil
		},
	}
	rmCmd.Flags().BoolVar(&purge, "purge", false, "also delete the profile directory and its credentials")

	cmd.AddCommand(addCmd, listCmd, rmCmd)
	return cmd
}

func switchCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "switch <id> [profile]",
		Short: "Switch an instance to another account profile and resume in place (S3)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			c, in, err := client.NewPool().Resolve(ctx, args[0])
			if err != nil {
				return err
			}
			prof := ""
			if len(args) == 2 {
				prof = args[1]
			} else {
				var list []proto.Profile
				if err := c.Call(ctx, "account.list", proto.AccountListParams{Harness: in.Adapter}, &list); err == nil {
					for _, p := range list {
						if !strings.EqualFold(p.Name, in.Account) {
							prof = p.Name
							break
						}
					}
				}
				if prof == "" {
					return fmt.Errorf("no alternative profile for %s on node %s (add one with `tenrein account add %s --name <n>`)", in.Adapter, in.NodeName, in.Adapter)
				}
			}

			if !yes {
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("account switch needs confirmation: pass --yes")
				}
				fmt.Fprintln(os.Stderr, complianceNotice)
				fmt.Printf("Switch %s to profile %q and restart in place? [y/N] ", in.DisplayName(), prof)
				var a string
				_, _ = fmt.Scanln(&a)
				if !strings.EqualFold(strings.TrimSpace(a), "y") {
					return fmt.Errorf("aborted")
				}
			}

			var res proto.ActionResult
			if err := c.Call(ctx, "account.switch", proto.AccountSwitchParams{
				ID:      in.ID,
				Profile: prof,
				Confirm: true,
			}, &res); err != nil {
				return err
			}
			if jsonOut {
				printJSON(res)
				return nil
			}
			fmt.Printf("%s: switched to profile %q and resumed in place\n", in.DisplayName(), prof)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "confirm the switch without prompting")
	return cmd
}
