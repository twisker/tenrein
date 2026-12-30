package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
)

func promptPassphrase(prompt string, confirm bool) (string, error) {
	if v := os.Getenv("TENREIN_ROOT_PASSPHRASE"); v != "" {
		return v, nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", nil
	}
	fmt.Fprint(os.Stderr, prompt)
	b1, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if !confirm || len(b1) == 0 {
		return string(b1), nil
	}
	fmt.Fprint(os.Stderr, "Confirm passphrase: ")
	b2, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(b1) != string(b2) {
		return "", errors.New("passphrases do not match")
	}
	return string(b1), nil
}

func unlockRoot(passFlag string) (*pki.RootKey, error) {
	b, err := pki.ReadRootBundle(paths.RootKeyFile())
	if err != nil {
		return nil, fmt.Errorf("root key not found at %s (run `tenrein key init` or `tenrein key import`): %w", paths.RootKeyFile(), err)
	}
	pass := passFlag
	if b.Enc != "none" && pass == "" {
		pass, err = promptPassphrase("Root key passphrase: ", false)
		if err != nil {
			return nil, err
		}
	}
	return pki.OpenRootBundle(b, pass)
}

func loadOrInitRoster(root *pki.RootKey) (*pki.RosterBundle, error) {
	b, err := pki.LoadRosterBundle(paths.RosterFile())
	if err == nil && b.Roster.Version > 0 {
		if err := b.Roster.Verify(root.Pub); err != nil {
			return nil, fmt.Errorf("local roster does not match root key: %w", err)
		}
		return b, nil
	}
	r, err := pki.NewRoster(root)
	if err != nil {
		return nil, err
	}
	return &pki.RosterBundle{Roster: *r, AddrClaims: map[string]pki.AddrClaim{}}, nil
}

func parseTTL(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, nil
	}
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("invalid ttl %q", s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	if strings.HasSuffix(s, "y") {
		years, err := strconv.Atoi(strings.TrimSuffix(s, "y"))
		if err != nil || years <= 0 {
			return 0, fmt.Errorf("invalid ttl %q", s)
		}
		return time.Duration(years) * 365 * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// ---- tenrein key ----

func keyCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "key", Short: "Manage the Ed25519 root key (trust root)"}

	var noPass, force, issueSelf bool
	var pass string
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Generate a new Ed25519 root key, initial roster, and local controller certificate",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(paths.RootKeyFile()); err == nil && !force {
				return fmt.Errorf("root key already exists at %s (pass --force to overwrite)", paths.RootKeyFile())
			}
			if !noPass && pass == "" {
				var err error
				pass, err = promptPassphrase("Passphrase for root key (empty for unencrypted): ", true)
				if err != nil {
					return err
				}
			}
			if noPass {
				pass = ""
			}
			root, err := pki.GenerateRoot()
			if err != nil {
				return err
			}
			if err := pki.SaveRoot(paths.RootKeyFile(), paths.RootCertFile(), root, pass); err != nil {
				return err
			}
			r, err := pki.NewRoster(root)
			if err != nil {
				return err
			}
			bundle := &pki.RosterBundle{Roster: *r, AddrClaims: map[string]pki.AddrClaim{}}
			if err := pki.SaveRosterBundle(paths.RosterFile(), bundle); err != nil {
				return err
			}

			var selfCertID string
			if issueSelf {
				cfg, _ := config.Load()
				pub, priv, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					return err
				}
				certPEM, cert, err := root.IssueCert(pub, pki.Claims{
					Role:       pki.RoleController,
					DeviceName: cfg.Node.Name,
					Scopes:     []string{"admin"},
				}, 365*24*time.Hour)
				if err != nil {
					return err
				}
				claims, _ := pki.ExtractClaims(cert)
				selfCertID = claims.ID
				keyPEM, _ := pki.EncodePrivKeyPEM(priv)
				_ = os.WriteFile(paths.DeviceKeyFile(), keyPEM, 0o600)
				_ = os.WriteFile(paths.DeviceCertFile(), certPEM, 0o600)
				_ = pki.SaveIssuedRecord(paths.IssuedCertsDir(), pki.IssuedRecord{
					Claims: *claims, PubKey: base64.StdEncoding.EncodeToString(pub),
					NotBefore: cert.NotBefore, NotAfter: cert.NotAfter, IssuedAt: time.Now().UTC(),
				})
			}

			if jsonOut {
				printJSON(map[string]any{
					"root_id":      root.ID(),
					"root_key":     paths.RootKeyFile(),
					"root_cert":    paths.RootCertFile(),
					"encrypted":    pass != "",
					"self_cert_id": selfCertID,
				})
				return nil
			}
			fmt.Printf("root key initialized: %s\n", root.ID())
			fmt.Printf("  key:    %s\n", paths.RootKeyFile())
			fmt.Printf("  cert:   %s\n", paths.RootCertFile())
			fmt.Printf("  roster: %s (v1)\n", paths.RosterFile())
			if selfCertID != "" {
				fmt.Printf("  local admin controller cert issued: %s\n", selfCertID)
			}
			fmt.Println("Keep a secure offline backup via `tenrein key export -o root-backup.json`.")
			return nil
		},
	}
	initCmd.Flags().BoolVar(&noPass, "no-passphrase", false, "store root key without passphrase")
	initCmd.Flags().StringVar(&pass, "passphrase", "", "passphrase (or set TENREIN_ROOT_PASSPHRASE)")
	initCmd.Flags().BoolVar(&force, "force", false, "overwrite existing root key")
	initCmd.Flags().BoolVar(&issueSelf, "issue-self", true, "also issue a local admin controller cert")

	var outFile string
	exportCmd := &cobra.Command{
		Use:   "export",
		Short: "Export the root key bundle for offline backup",
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := os.ReadFile(paths.RootKeyFile())
			if err != nil {
				return fmt.Errorf("no root key at %s: %w", paths.RootKeyFile(), err)
			}
			if outFile == "" || outFile == "-" {
				_, err = os.Stdout.Write(data)
				return err
			}
			if err := os.WriteFile(outFile, data, 0o600); err != nil {
				return err
			}
			fmt.Printf("exported root key bundle to %s (mode 0600)\n", outFile)
			return nil
		},
	}
	exportCmd.Flags().StringVarP(&outFile, "out", "o", "", "output file (default: stdout)")

	var importForce bool
	importCmd := &cobra.Command{
		Use:   "import <file>",
		Short: "Import an exported root key bundle",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(paths.RootKeyFile()); err == nil && !importForce {
				return fmt.Errorf("root key already exists at %s (pass --force to overwrite)", paths.RootKeyFile())
			}
			b, err := pki.ReadRootBundle(args[0])
			if err != nil {
				return fmt.Errorf("invalid bundle: %w", err)
			}
			if b.Version != 1 || b.CertPEM == "" || b.Ciphertext == "" {
				return errors.New("corrupt root key bundle")
			}
			if err := os.MkdirAll(paths.KeysDir(), 0o700); err != nil {
				return err
			}
			raw, _ := json.MarshalIndent(b, "", "  ")
			if err := os.WriteFile(paths.RootKeyFile(), append(raw, '\n'), 0o600); err != nil {
				return err
			}
			if err := os.WriteFile(paths.RootCertFile(), []byte(b.CertPEM), 0o600); err != nil {
				return err
			}
			id, _ := pki.FingerprintFromBase64(b.PubKey)
			fmt.Printf("imported root key %s (enc=%s)\n", id, b.Enc)
			return nil
		},
	}
	importCmd.Flags().BoolVar(&importForce, "force", false, "overwrite existing root key")

	cmd.AddCommand(initCmd, exportCmd, importCmd)
	return cmd
}

// ---- tenrein cert ----

func certCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "cert", Short: "Issue, list, and revoke controller certificates"}

	var scopesStr, nodesStr, ttlStr, outDir, pass string
	var installLocal bool
	issueCmd := &cobra.Command{
		Use:   "issue <device>",
		Short: "Issue a controller certificate signed by the root key",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			device := args[0]
			var scopes []string
			for _, s := range strings.Split(scopesStr, ",") {
				if s = strings.TrimSpace(s); s != "" {
					scopes = append(scopes, s)
				}
			}
			if err := pki.ValidateScopes(scopes); err != nil {
				return err
			}
			var nodeFilter []string
			for _, n := range strings.Split(nodesStr, ",") {
				if n = strings.TrimSpace(n); n != "" {
					nodeFilter = append(nodeFilter, n)
				}
			}
			ttl, err := parseTTL(ttlStr)
			if err != nil {
				return err
			}
			root, err := unlockRoot(pass)
			if err != nil {
				return err
			}
			pub, priv, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return err
			}
			certPEM, cert, err := root.IssueCert(pub, pki.Claims{
				Role:       pki.RoleController,
				DeviceName: device,
				Scopes:     scopes,
				NodeFilter: nodeFilter,
			}, ttl)
			if err != nil {
				return err
			}
			claims, _ := pki.ExtractClaims(cert)
			keyPEM, err := pki.EncodePrivKeyPEM(priv)
			if err != nil {
				return err
			}
			rec := pki.IssuedRecord{
				Claims: *claims, PubKey: base64.StdEncoding.EncodeToString(pub),
				NotBefore: cert.NotBefore, NotAfter: cert.NotAfter, IssuedAt: time.Now().UTC(),
			}
			if err := pki.SaveIssuedRecord(paths.IssuedCertsDir(), rec); err != nil {
				return err
			}

			dest := outDir
			if installLocal {
				dest = paths.KeysDir()
			} else if dest == "" {
				dest = filepath.Join(paths.Root(), "certs", device+"-"+claims.ID[:6])
			}
			if err := os.MkdirAll(dest, 0o700); err != nil {
				return err
			}
			_ = os.WriteFile(filepath.Join(dest, "device.key"), keyPEM, 0o600)
			_ = os.WriteFile(filepath.Join(dest, "device.crt"), certPEM, 0o600)
			_ = os.WriteFile(filepath.Join(dest, "root.crt"), root.CertPEM, 0o600)
			if rb, err := os.ReadFile(paths.RosterFile()); err == nil {
				_ = os.WriteFile(filepath.Join(dest, "roster.json"), rb, 0o600)
			}

			if jsonOut {
				printJSON(map[string]any{"cert": rec, "dir": dest})
				return nil
			}
			fmt.Printf("issued controller certificate %s for %q\n", claims.ID, device)
			fmt.Printf("  scopes:  %s\n", strings.Join(scopes, ", "))
			if len(nodeFilter) > 0 {
				fmt.Printf("  nodes:   %s\n", strings.Join(nodeFilter, ", "))
			}
			fmt.Printf("  expires: %s\n", cert.NotAfter.Format(time.RFC3339))
			fmt.Printf("  files:   %s\n", dest)
			if !installLocal {
				fmt.Println("Copy device.key, device.crt, root.crt into ~/.tenrein/keys/ (and roster.json into ~/.tenrein/) on the target device.")
			}
			return nil
		},
	}
	issueCmd.Flags().StringVar(&scopesStr, "scopes", "read,input,approve", "comma-separated scopes ("+strings.Join(pki.AllScopes, ",")+")")
	issueCmd.Flags().StringVar(&nodesStr, "nodes", "", "optional comma-separated node names/IDs to restrict access")
	issueCmd.Flags().StringVar(&ttlStr, "ttl", "90d", "validity duration (e.g. 90d, 1y, 720h)")
	issueCmd.Flags().StringVar(&outDir, "out", "", "directory to write device.key/device.crt/root.crt")
	issueCmd.Flags().BoolVar(&installLocal, "install", false, "install directly as this machine's controller certificate")
	issueCmd.Flags().StringVar(&pass, "passphrase", "", "root key passphrase")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List issued certificates and revocation status",
		RunE: func(cmd *cobra.Command, args []string) error {
			recs, err := pki.ListIssuedRecords(paths.IssuedCertsDir())
			if err != nil {
				return err
			}
			bundle, _ := pki.LoadRosterBundle(paths.RosterFile())
			type row struct {
				pki.IssuedRecord
				Revoked bool `json:"revoked"`
			}
			var rows []row
			for _, r := range recs {
				rev := bundle != nil && bundle.Roster.IsRevoked(r.ID)
				rows = append(rows, row{IssuedRecord: r, Revoked: rev})
			}
			if jsonOut {
				printJSON(rows)
				return nil
			}
			if len(rows) == 0 {
				fmt.Println("no issued certificates recorded")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tROLE\tDEVICE\tSCOPES\tEXPIRES\tSTATUS")
			for _, r := range rows {
				st := "active"
				if r.Revoked {
					st = "REVOKED"
				} else if time.Now().After(r.NotAfter) {
					st = "expired"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Role, r.DeviceName, strings.Join(r.Scopes, ","), r.NotAfter.Format("2006-01-02"), st)
			}
			return tw.Flush()
		},
	}

	var revokePass string
	revokeCmd := &cobra.Command{
		Use:   "revoke <cert-id>",
		Short: "Revoke a certificate and push the updated roster to all nodes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			certID := strings.TrimSpace(args[0])
			root, err := unlockRoot(revokePass)
			if err != nil {
				return err
			}
			bundle, err := loadOrInitRoster(root)
			if err != nil {
				return err
			}
			if !bundle.Roster.RevokeCert(certID) {
				fmt.Printf("certificate %s is already revoked\n", certID)
				return nil
			}
			bundle.Roster.Version++
			if err := bundle.Roster.Sign(root); err != nil {
				return err
			}
			if err := pki.SaveRosterBundle(paths.RosterFile(), bundle); err != nil {
				return err
			}
			ctx, cancel := ctxTimeout()
			defer cancel()
			pushRes := client.NewPool().PushRoster(ctx, bundle)
			if jsonOut {
				printJSON(map[string]any{"revoked": certID, "roster_version": bundle.Roster.Version, "sync": errMapStrings(pushRes)})
				return nil
			}
			fmt.Printf("revoked %s (roster v%d)\n", certID, bundle.Roster.Version)
			for name, err := range pushRes {
				if err != nil {
					fmt.Printf("  node %s: pending (%v)\n", name, err)
				} else {
					fmt.Printf("  node %s: synced\n", name)
				}
			}
			return nil
		},
	}
	revokeCmd.Flags().StringVar(&revokePass, "passphrase", "", "root key passphrase")

	cmd.AddCommand(issueCmd, listCmd, revokeCmd)
	return cmd
}

func errMapStrings(m map[string]error) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v == nil {
			out[k] = "ok"
		} else {
			out[k] = v.Error()
		}
	}
	return out
}

// ---- node join / approve / list / remove (FR-SEC-03, §11) ----

func nodeMeshCmds() []*cobra.Command {
	var joinName, completeCode string
	var pairPort int
	joinCmd := &cobra.Command{
		Use:   "join",
		Short: "Generate a node key and display a one-time pairing code (QR + text)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load()
			if joinName == "" {
				joinName = cfg.Node.Name
			}
			// Load or create node key.
			var priv ed25519.PrivateKey
			if data, err := os.ReadFile(paths.NodeKeyFile()); err == nil {
				priv, err = pki.ParsePrivKeyPEM(data)
				if err != nil {
					return err
				}
			} else {
				_, priv, err = ed25519.GenerateKey(rand.Reader)
				if err != nil {
					return err
				}
				keyPEM, err := pki.EncodePrivKeyPEM(priv)
				if err != nil {
					return err
				}
				if err := os.MkdirAll(paths.KeysDir(), 0o700); err != nil {
					return err
				}
				if err := os.WriteFile(paths.NodeKeyFile(), keyPEM, 0o600); err != nil {
					return err
				}
			}
			pub := priv.Public().(ed25519.PublicKey)

			// Offline completion path (`tenrein node join --complete TRNACK1-...`).
			if completeCode != "" {
				resp, err := pki.DecodePairResponse(completeCode)
				if err != nil {
					return err
				}
				return installJoinResponse(pub, resp)
			}

			// Start one-time pairing HTTP listener on safe local / virtual IPs.
			tokBytes := make([]byte, 16)
			_, _ = rand.Read(tokBytes)
			token := hex.EncodeToString(tokBytes)

			prov := netx.ForConfig(cfg.Network)
			ctx, cancel := signalContext()
			defer cancel()
			bindAddrs, _ := prov.BindAddrs(ctx, pairPort)
			if len(bindAddrs) == 0 {
				bindAddrs = []string{fmt.Sprintf("127.0.0.1:%d", pairPort)}
			}

			done := make(chan *pki.PairResponse, 1)
			mux := http.NewServeMux()
			mux.HandleFunc("POST /pair", func(w http.ResponseWriter, r *http.Request) {
				var resp pki.PairResponse
				if err := json.NewDecoder(r.Body).Decode(&resp); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				if resp.Token != token {
					http.Error(w, "invalid token", http.StatusForbidden)
					return
				}
				if err := installJoinResponse(pub, &resp); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				w.WriteHeader(200)
				select {
				case done <- &resp:
				default:
				}
			})

			srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			var actualAddrs []string
			var listeners []net.Listener
			for _, a := range bindAddrs {
				ln, err := net.Listen("tcp", a)
				if err != nil {
					continue
				}
				listeners = append(listeners, ln)
				actualAddrs = append(actualAddrs, ln.Addr().String())
				go func(l net.Listener) { _ = srv.Serve(l) }(ln)
			}
			defer func() {
				sctx, sc := context.WithTimeout(context.Background(), time.Second)
				defer sc()
				_ = srv.Shutdown(sctx)
				for _, l := range listeners {
					_ = l.Close()
				}
			}()

			// Prefer non-loopback virtual addrs first in the pairing code.
			var orderedAddrs []string
			for _, a := range actualAddrs {
				if !strings.HasPrefix(a, "127.") {
					orderedAddrs = append(orderedAddrs, a)
				}
			}
			for _, a := range actualAddrs {
				if strings.HasPrefix(a, "127.") {
					orderedAddrs = append(orderedAddrs, a)
				}
			}

			req := pki.PairRequest{
				Name:   joinName,
				PubKey: base64.StdEncoding.EncodeToString(pub),
				OS:     runtime.GOOS,
				Arch:   runtime.GOARCH,
				Addrs:  orderedAddrs,
				Token:  token,
			}
			code, err := req.Encode()
			if err != nil {
				return err
			}
			if qr, err := pki.RenderQR(code); err == nil {
				fmt.Print(qr)
			}
			fmt.Printf("Node ID: %s (%s, %s/%s)\n", pki.Fingerprint(pub), joinName, runtime.GOOS, runtime.GOARCH)
			fmt.Printf("Run this on your controller (holding the root key):\n\n  tenrein node approve %s\n\n", code)
			fmt.Println("Waiting for approval (Ctrl-C to cancel, or use `tenrein node join --complete <TRNACK1-...>` offline)...")

			select {
			case <-done:
				fmt.Printf("✓ Node %s joined successfully! Start or restart `tenrein node run` to enable mTLS.\n", pki.Fingerprint(pub))
				return nil
			case <-ctx.Done():
				return errors.New("cancelled")
			case <-time.After(10 * time.Minute):
				return errors.New("pairing timed out after 10 minutes")
			}
		},
	}
	joinCmd.Flags().StringVar(&joinName, "name", "", "node display name (default: config node.name)")
	joinCmd.Flags().IntVar(&pairPort, "port", 7434, "temporary pairing listener port")
	joinCmd.Flags().StringVar(&completeCode, "complete", "", "complete pairing offline with a TRNACK1-... response")

	var approveAddr, approvePass string
	var approveOffline bool
	approveCmd := &cobra.Command{
		Use:   "approve <code>",
		Short: "Approve a joining node and add it to the signed roster",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req, err := pki.DecodePairRequest(args[0])
			if err != nil {
				return err
			}
			root, err := unlockRoot(approvePass)
			if err != nil {
				return err
			}
			rawPub, _ := base64.StdEncoding.DecodeString(req.PubKey)
			nodePub := ed25519.PublicKey(rawPub)
			nodeID := pki.Fingerprint(nodePub)

			certPEM, cert, err := root.IssueCert(nodePub, pki.Claims{
				Role:       pki.RoleNode,
				DeviceName: req.Name,
			}, 5*365*24*time.Hour)
			if err != nil {
				return err
			}
			claims, _ := pki.ExtractClaims(cert)
			_ = pki.SaveIssuedRecord(paths.IssuedCertsDir(), pki.IssuedRecord{
				Claims: *claims, PubKey: req.PubKey,
				NotBefore: cert.NotBefore, NotAfter: cert.NotAfter, IssuedAt: time.Now().UTC(),
			})

			bundle, err := loadOrInitRoster(root)
			if err != nil {
				return err
			}
			cfg, _ := config.Load()
			ctrlPort := cfg.Network.Port
			if ctrlPort <= 0 {
				ctrlPort = netx.DefaultPort
			}
			var nodeAddrs []string
			if approveAddr != "" {
				nodeAddrs = append(nodeAddrs, approveAddr)
			}
			for _, pa := range req.Addrs {
				if h, _, err := net.SplitHostPort(pa); err == nil {
					nodeAddrs = append(nodeAddrs, net.JoinHostPort(h, strconv.Itoa(ctrlPort)))
				}
			}
			bundle.Roster.UpsertNode(pki.RosterNode{
				ID:     nodeID,
				Name:   req.Name,
				PubKey: req.PubKey,
				CertID: claims.ID,
				OS:     req.OS,
				Arch:   req.Arch,
				Addrs:  dedup(nodeAddrs),
			})
			bundle.Roster.Version++
			if err := bundle.Roster.Sign(root); err != nil {
				return err
			}
			if err := pki.SaveRosterBundle(paths.RosterFile(), bundle); err != nil {
				return err
			}

			pairResp := pki.PairResponse{
				Token:       req.Token,
				NodeCertPEM: string(certPEM),
				RootCertPEM: string(root.CertPEM),
				Bundle:      *bundle,
			}

			// Push updated roster to already-joined nodes.
			ctx, cancel := ctxTimeout()
			defer cancel()
			_ = client.NewPool().PushRoster(ctx, bundle)

			delivered := false
			if !approveOffline && req.Token != "" && len(req.Addrs) > 0 {
				body, _ := json.Marshal(pairResp)
				hc := &http.Client{Timeout: 3 * time.Second}
				for _, pa := range req.Addrs {
					resp, err := hc.Post("http://"+pa+"/pair", "application/json", bytes.NewReader(body))
					if err == nil {
						resp.Body.Close()
						if resp.StatusCode == 200 {
							delivered = true
							break
						}
					}
				}
			}

			if jsonOut {
				res := map[string]any{"node_id": nodeID, "name": req.Name, "cert_id": claims.ID, "roster_version": bundle.Roster.Version, "delivered": delivered}
				if !delivered {
					ack, _ := pairResp.Encode()
					res["complete_code"] = ack
				}
				printJSON(res)
				return nil
			}
			fmt.Printf("approved node %s (%s), roster v%d\n", req.Name, nodeID, bundle.Roster.Version)
			if delivered {
				fmt.Println("✓ certificate and roster delivered to the joining node")
			} else {
				ack, _ := pairResp.Encode()
				fmt.Printf("Could not reach the joining node directly. Finish pairing on %s with:\n\n  tenrein node join --complete %s\n", req.Name, ack)
			}
			return nil
		},
	}
	approveCmd.Flags().StringVar(&approveAddr, "addr", "", "override node control address (ip:port)")
	approveCmd.Flags().BoolVar(&approveOffline, "offline", false, "do not dial the joining node; print offline completion code")
	approveCmd.Flags().StringVar(&approvePass, "passphrase", "", "root key passphrase")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List nodes in the roster and their reachability",
		RunE: func(cmd *cobra.Command, args []string) error {
			pool := client.NewPool()
			ctx, cancel := ctxTimeout()
			defer cancel()
			_, _ = pool.SyncRoster(ctx)
			res, _ := pool.ListAll(ctx)
			targets := pool.Targets()
			if res != nil {
				targets = res.Nodes
			}
			type row struct {
				ID     string   `json:"id"`
				Name   string   `json:"name"`
				Status string   `json:"status"`
				Local  bool     `json:"local"`
				Addrs  []string `json:"addrs,omitempty"`
				Error  string   `json:"error,omitempty"`
			}
			var rows []row
			for _, t := range targets {
				st := "ONLINE"
				errStr := ""
				if !t.Online {
					st = "NODE_OFFLINE"
					if t.Err != nil {
						errStr = t.Err.Error()
					}
				}
				rows = append(rows, row{ID: t.ID, Name: t.Name, Status: st, Local: t.IsLocal, Addrs: t.Addrs, Error: errStr})
			}
			if jsonOut {
				printJSON(rows)
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tADDRS")
			for _, r := range rows {
				addr := strings.Join(r.Addrs, ",")
				if r.Local {
					addr = "local"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.ID, r.Name, r.Status, addr)
			}
			return tw.Flush()
		},
	}

	var rmPass string
	removeCmd := &cobra.Command{
		Use:   "remove <id|name>",
		Short: "Remove a node from the roster and revoke its certificate",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := unlockRoot(rmPass)
			if err != nil {
				return err
			}
			bundle, err := loadOrInitRoster(root)
			if err != nil {
				return err
			}
			removed, ok := bundle.Roster.RemoveNode(args[0])
			if !ok {
				return fmt.Errorf("node %q not found in roster", args[0])
			}
			bundle.Roster.Version++
			if err := bundle.Roster.Sign(root); err != nil {
				return err
			}
			if err := pki.SaveRosterBundle(paths.RosterFile(), bundle); err != nil {
				return err
			}
			ctx, cancel := ctxTimeout()
			defer cancel()
			_ = client.NewPool().PushRoster(ctx, bundle)
			if jsonOut {
				printJSON(map[string]any{"removed": removed, "roster_version": bundle.Roster.Version})
				return nil
			}
			fmt.Printf("removed node %s (%s) and revoked cert %s (roster v%d)\n", removed.Name, removed.ID, removed.CertID, bundle.Roster.Version)
			return nil
		},
	}
	removeCmd.Flags().StringVar(&rmPass, "passphrase", "", "root key passphrase")

	return []*cobra.Command{joinCmd, approveCmd, listCmd, removeCmd}
}

func installJoinResponse(pub ed25519.PublicKey, resp *pki.PairResponse) error {
	rootCert, err := pki.ParseCertPEM([]byte(resp.RootCertPEM))
	if err != nil {
		return fmt.Errorf("invalid root cert: %w", err)
	}
	rootPub, ok := rootCert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return errors.New("root cert is not Ed25519")
	}
	nodeCert, err := pki.ParseCertPEM([]byte(resp.NodeCertPEM))
	if err != nil {
		return fmt.Errorf("invalid node cert: %w", err)
	}
	certPub, ok := nodeCert.PublicKey.(ed25519.PublicKey)
	if !ok || !pub.Equal(certPub) {
		return errors.New("node cert does not match this node's key")
	}
	if err := resp.Bundle.Roster.Verify(rootPub); err != nil {
		return fmt.Errorf("invalid roster signature: %w", err)
	}
	if err := os.MkdirAll(paths.KeysDir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(paths.RootCertFile(), []byte(resp.RootCertPEM), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(paths.NodeCertFile(), []byte(resp.NodeCertPEM), 0o600); err != nil {
		return err
	}
	return pki.SaveRosterBundle(paths.RosterFile(), &resp.Bundle)
}

func dedup(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
