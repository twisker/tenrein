package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/skills"
)

// skillInstallResult reports where the unified TenRein skill was written.
type skillInstallResult struct {
	Installed []string `json:"installed"`
}

// installUnifiedSkills writes the embedded TenRein SKILL.md (and SKILL.zh-CN.md)
// into target directories. When customDir is non-empty, it installs only there.
// When isolatedOnly is true (e.g. TENREIN_HOME override in tests), it installs
// only into <TENREIN_HOME>/skills/tenrein without touching $HOME.
func installUnifiedSkills(customDir string, isolatedOnly bool) ([]string, error) {
	var targets []string
	if customDir != "" {
		targets = []string{customDir}
	} else if isolatedOnly {
		targets = []string{filepath.Join(paths.Root(), "skills", "tenrein")}
	} else {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			targets = []string{filepath.Join(paths.Root(), "skills", "tenrein")}
		} else {
			candidates := []struct {
				detect string
				dest   string
			}{
				{filepath.Join(home, ".claude"), filepath.Join(home, ".claude", "skills", "tenrein")},
				{filepath.Join(home, ".codex"), filepath.Join(home, ".codex", "skills", "tenrein")},
				{filepath.Join(home, ".gemini", "antigravity"), filepath.Join(home, ".gemini", "antigravity", "skills", "tenrein")},
				{filepath.Join(home, ".gemini"), filepath.Join(home, ".gemini", "skills", "tenrein")},
				{filepath.Join(home, ".agents"), filepath.Join(home, ".agents", "skills", "tenrein")},
			}
			for _, c := range candidates {
				if st, err := os.Stat(c.detect); err == nil && st.IsDir() {
					targets = append(targets, c.dest)
				}
			}
			// Always also install a canonical copy under ~/.tenrein/skills/tenrein.
			targets = append(targets, filepath.Join(paths.Root(), "skills", "tenrein"))
		}
	}

	var installed []string
	for _, dir := range targets {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return installed, fmt.Errorf("create skill dir %s: %w", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skills.UnifiedEN), 0o644); err != nil {
			return installed, fmt.Errorf("write SKILL.md in %s: %w", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.zh-CN.md"), []byte(skills.UnifiedZH), 0o644); err != nil {
			return installed, fmt.Errorf("write SKILL.zh-CN.md in %s: %w", dir, err)
		}
		installed = append(installed, dir)
	}
	return installed, nil
}

func skillCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install or inspect the unified TenRein AI harness skill",
	}

	var customDir string
	installCmd := &cobra.Command{
		Use:   "install",
		Short: "Install the unified TenRein skill into detected AI harnesses (Claude, Codex, Gemini, Antigravity)",
		RunE: func(cmd *cobra.Command, args []string) error {
			installed, err := installUnifiedSkills(customDir, false)
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(skillInstallResult{Installed: installed})
				return nil
			}
			fmt.Printf("✓ Installed TenRein skill into %d location(s):\n", len(installed))
			for _, d := range installed {
				fmt.Println("  " + d)
			}
			return nil
		},
	}
	installCmd.Flags().StringVar(&customDir, "dir", "", "install into a specific directory instead of auto-detecting harnesses")

	pathCmd := &cobra.Command{
		Use:   "path",
		Short: "Print the canonical installed skill path",
		Run: func(cmd *cobra.Command, args []string) {
			p := filepath.Join(paths.Root(), "skills", "tenrein", "SKILL.md")
			if jsonOut {
				printJSON(map[string]string{"en": p, "zh": filepath.Join(paths.Root(), "skills", "tenrein", "SKILL.zh-CN.md")})
				return
			}
			fmt.Println(p)
		},
	}

	cmd.AddCommand(installCmd, pathCmd)
	return cmd
}
