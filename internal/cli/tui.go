package cli

import (
	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/i18n"
	"github.com/twisker/tenrein/internal/tui"
)

func tuiCmd() *cobra.Command {
	var lang string
	cmd := &cobra.Command{
		Use:   "tui",
		Short: "Open the interactive console",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load()
			pref := cfg.UI.Lang
			if lang != "" {
				pref = lang
			}
			return tui.Run(i18n.Detect(pref), selfPath())
		},
	}
	cmd.Flags().StringVar(&lang, "lang", "", "en | zh (default: config ui.lang, then system locale)")
	return cmd
}
