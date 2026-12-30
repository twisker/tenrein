package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/webui"
)

func webCmd() *cobra.Command {
	var port int
	var token string
	var noQR bool
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Start the mobile-friendly web console (binds virtual NIC + localhost only)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load()
			if port <= 0 {
				port = cfg.Web.Port
			}
			if token == "" {
				token = cfg.Web.Token
			}
			if token == "" {
				b := make([]byte, 24)
				_, _ = rand.Read(b)
				token = hex.EncodeToString(b)
			}
			ctx, cancel := signalContext()
			defer cancel()

			pool := client.NewPool()
			_, _ = pool.SyncRoster(ctx)
			handler := webui.Handler(&webui.PoolBackend{Pool: pool}, token)

			prov := netx.ForConfig(cfg.Network)
			addrs, _ := prov.BindAddrs(ctx, port)
			if len(addrs) == 0 {
				addrs = []string{fmt.Sprintf("127.0.0.1:%d", port)}
			}

			srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
			go func() {
				<-ctx.Done()
				sctx, sc := context.WithTimeout(context.Background(), time.Second)
				defer sc()
				_ = srv.Shutdown(sctx)
			}()

			var bound []string
			var primaryURL string
			for _, addr := range addrs {
				host, _, err := net.SplitHostPort(addr)
				if err != nil || !netx.IsSafeBindIP(host) {
					continue
				}
				ln, err := net.Listen("tcp", addr)
				if err != nil {
					continue
				}
				bound = append(bound, ln.Addr().String())
				u := fmt.Sprintf("http://%s/?token=%s", ln.Addr().String(), token)
				if primaryURL == "" || !strings.HasPrefix(ln.Addr().String(), "127.") {
					primaryURL = u
				}
				go func(l net.Listener) {
					if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
						fmt.Printf("web listener %s: %v\n", l.Addr().String(), err)
					}
				}(ln)
			}
			if len(bound) == 0 {
				return fmt.Errorf("could not bind any safe address on port %d", port)
			}

			if !noQR && primaryURL != "" {
				if qr, err := pki.RenderQR(primaryURL); err == nil {
					fmt.Print(qr)
				}
			}
			fmt.Println("TenRein Mobile Web Console listening on:")
			for _, a := range bound {
				fmt.Printf("  console: http://%s/?token=%s\n", a, token)
				fmt.Printf("  widget:  http://%s/widget?token=%s\n", a, token)
			}
			fmt.Println("\nScan the QR code from your phone on the same EasyTier/LAN network. Press Ctrl-C to stop.")
			<-ctx.Done()
			return nil
		},
	}
	cmd.Flags().IntVar(&port, "port", 0, "listen port (default: config web.port = 7435)")
	cmd.Flags().StringVar(&token, "token", "", "access token (default: config web.token or random per run)")
	cmd.Flags().BoolVar(&noQR, "no-qr", false, "do not print QR code")
	return cmd
}
