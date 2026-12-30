package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/node"
	"github.com/twisker/tenrein/internal/paths"
)

func browserCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "browser",
		Short: "Manage the TenRein browser extension bridge (ChatGPT Web, Claude.ai, Gemini Web, DeepSeek Chat)",
	}

	tokenCmd := &cobra.Command{
		Use:   "token",
		Short: "Print (or generate) the local bearer token for the TenRein browser extension",
		RunE: func(cmd *cobra.Command, args []string) error {
			tok, err := node.EnsureBrowserToken()
			if err != nil {
				return err
			}
			cfg, _ := config.Load()
			if jsonOut {
				printJSON(map[string]any{
					"listen":     cfg.Browser.Listen,
					"token_file": paths.BrowserTokenFile(),
					"token":      tok,
				})
				return nil
			}
			fmt.Printf("bridge url: http://%s\n", cfg.Browser.Listen)
			fmt.Printf("token:      %s\n", tok)
			fmt.Printf("token file: %s\n", paths.BrowserTokenFile())
			fmt.Println("\nLoad `extensions/browser/` in chrome://extensions (Developer mode -> Load unpacked) and paste this token in the TenRein popup.")
			return nil
		},
	}

	cmd.AddCommand(tokenCmd)
	return cmd
}
