package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/webui"
)

// desktopCmd launches TenRein's desktop GUI controller in a standalone app
// window (Chrome/Edge/Brave --app mode when available, or default browser)
// backed by a local loopback multi-node server with a random 256-bit token (FR-G9).
func desktopCmd() *cobra.Command {
	var noOpen bool
	cmd := &cobra.Command{
		Use:   "desktop",
		Short: "Open the desktop GUI console (standalone window, multi-node)",
		RunE: func(cmd *cobra.Command, args []string) error {
			b := make([]byte, 24)
			_, _ = rand.Read(b)
			token := hex.EncodeToString(b)

			ctx, cancel := signalContext()
			defer cancel()

			pool := client.NewPool()
			_, _ = pool.SyncRoster(ctx)
			handler := webui.Handler(&webui.PoolBackend{Pool: pool}, token)

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return err
			}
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

			url := fmt.Sprintf("http://%s/?token=%s", ln.Addr().String(), token)
			fmt.Printf("TenRein Desktop Console: %s\nPress Ctrl-C to close.\n", url)
			if !noOpen {
				if err := openDesktopWindow(url); err != nil {
					fmt.Printf("Could not open window automatically (%v); open the URL above in your browser.\n", err)
				}
			}
			<-ctx.Done()
			return nil
		},
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "print the URL without launching a window")
	return cmd
}

func openDesktopWindow(url string) error {
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		} {
			if _, err := exec.LookPath(app); err == nil {
				return exec.Command(app, "--app="+url, "--window-size=1180,780").Start()
			}
		}
		return exec.Command("open", url).Start()
	case "windows":
		for _, bin := range []string{"msedge", "chrome"} {
			if p, err := exec.LookPath(bin); err == nil {
				return exec.Command(p, "--app="+url, "--window-size=1180,780").Start()
			}
		}
		return exec.Command("cmd", "/c", "start", "", url).Start()
	default:
		for _, bin := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
			if p, err := exec.LookPath(bin); err == nil {
				return exec.Command(p, "--app="+url, "--window-size=1180,780").Start()
			}
		}
		return exec.Command("xdg-open", url).Start()
	}
}
