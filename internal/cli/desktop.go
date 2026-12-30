package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/webui"
)

// desktopCmd launches TenRein's desktop GUI controller in a standalone app
// window (Chrome/Edge/Brave --app mode when available, or default browser)
// backed by a local loopback multi-node server with a random 256-bit token (FR-G9).
// Supports minimizing to the native OS system tray (showing ONLY traffic lights + Harness names).
func desktopCmd() *cobra.Command {
	var noOpen bool
	var noTray bool
	var trayOnly bool
	cmd := &cobra.Command{
		Use:   "desktop",
		Short: "Open the desktop GUI console (with optional minimize-to-tray traffic lights)",
		RunE: func(cmd *cobra.Command, args []string) error {
			b := make([]byte, 24)
			_, _ = rand.Read(b)
			token := hex.EncodeToString(b)

			sigCtx, stopSig := signalContext()
			defer stopSig()
			ctx, cancel := context.WithCancel(sigCtx)
			defer cancel()

			pool := client.NewPool()
			_, _ = pool.SyncRoster(ctx)

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return err
			}
			baseURL := fmt.Sprintf("http://%s", ln.Addr().String())

			var winMu sync.Mutex
			var winCmd *exec.Cmd

			openWin := func(instanceID string) {
				target := fmt.Sprintf("%s/?token=%s", baseURL, token)
				if instanceID != "" {
					target += "&focus=" + url.QueryEscape(instanceID) + "#inst=" + url.QueryEscape(instanceID)
				}
				winMu.Lock()
				defer winMu.Unlock()
				if c, err := openDesktopWindow(target); err == nil && c != nil {
					winCmd = c
				}
			}
			minimizeWin := func() {
				winMu.Lock()
				c := winCmd
				winCmd = nil
				winMu.Unlock()
				if c != nil && c.Process != nil {
					_ = c.Process.Kill()
				}
			}

			var trayCmd *exec.Cmd
			trayActive := false
			if !noTray {
				trayCmd, trayActive = startSystemTray(baseURL, token)
				if trayCmd != nil {
					defer func() {
						if trayCmd.Process != nil {
							_ = trayCmd.Process.Kill()
						}
					}()
				}
			}

			handler := webui.HandlerWithOptions(&webui.PoolBackend{Pool: pool}, token, webui.Options{
				DesktopMode: true,
				TrayActive:  trayActive,
				OnMinimize:  minimizeWin,
				OnOpen:      openWin,
				OnQuit:      cancel,
			})

			srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
			go func() {
				<-ctx.Done()
				sctx, sc := context.WithTimeout(context.Background(), time.Second)
				defer sc()
				_ = srv.Shutdown(sctx)
			}()
			go func() {
				if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
					fmt.Printf("desktop server: %v\n", err)
				}
			}()

			launchURL := fmt.Sprintf("%s/?token=%s", baseURL, token)
			fmt.Printf("TenRein Desktop Console: %s\n", launchURL)
			if trayActive {
				fmt.Println("System tray active (shows traffic lights + Harness names). Close window or click Tray to minimize; quit from tray or press Ctrl-C.")
			} else {
				fmt.Println("Press Ctrl-C to close. (Tip: run `make tray` on macOS to enable menu-bar traffic-light tray.)")
			}
			if !noOpen && !trayOnly {
				openWin("")
			}
			<-ctx.Done()
			minimizeWin()
			return nil
		},
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "print the URL without launching a window")
	cmd.Flags().BoolVar(&noTray, "no-tray", false, "disable the OS system tray companion")
	cmd.Flags().BoolVar(&trayOnly, "tray-only", false, "start minimized directly in the system tray")
	return cmd
}

func openDesktopWindow(targetURL string) (*exec.Cmd, error) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		} {
			if _, err := exec.LookPath(app); err == nil {
				c = exec.Command(app, "--app="+targetURL, "--window-size=1220,800")
				break
			}
		}
		if c == nil {
			c = exec.Command("open", targetURL)
		}
	case "windows":
		for _, bin := range []string{"msedge", "chrome"} {
			if p, err := exec.LookPath(bin); err == nil {
				c = exec.Command(p, "--app="+targetURL, "--window-size=1220,800")
				break
			}
		}
		if c == nil {
			c = exec.Command("cmd", "/c", "start", "", targetURL)
		}
	default:
		for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
			if p, err := exec.LookPath(bin); err == nil {
				c = exec.Command(p, "--app="+targetURL, "--window-size=1220,800")
				break
			}
		}
		if c == nil {
			c = exec.Command("xdg-open", targetURL)
		}
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	return c, nil
}
