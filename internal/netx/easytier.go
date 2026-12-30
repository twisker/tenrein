package netx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/config"
)

// DefaultEasyTierPeers lists public EasyTier bootstrap nodes (FR-NET-01).
var DefaultEasyTierPeers = []string{
	"tcp://public.easytier.cn:11010",
}

// EasyTier implements Provider using an external easytier-core / easytier-cli
// installation (FR-NET-01..05).
type EasyTier struct {
	cfg config.Network
	// runCLI is overridable in tests.
	runCLI func(ctx context.Context, args ...string) ([]byte, error)
}

// NewEasyTier creates an EasyTier provider from network config.
func NewEasyTier(cfg config.Network) *EasyTier {
	return &EasyTier{
		cfg: cfg,
		runCLI: func(ctx context.Context, args ...string) ([]byte, error) {
			bin, err := FindEasyTierBin("easytier-cli")
			if err != nil {
				return nil, fmt.Errorf("easytier-cli not found (run `tenrein net install-easytier`)")
			}
			cmd := exec.CommandContext(ctx, bin, args...)
			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out
			err = cmd.Run()
			return out.Bytes(), err
		},
	}
}

func (e *EasyTier) Name() string { return "easytier" }

// Status queries `easytier-cli` for node virtual IP and peers (FR-NET-03).
func (e *EasyTier) Status(ctx context.Context) (*Status, error) {
	st := &Status{Provider: "easytier"}
	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// 1. Query local node info.
	if out, err := e.runCLI(tctx, "-o", "json", "node"); err == nil {
		if vip, host, ok := parseNodeJSON(out); ok {
			st.Online = vip != ""
			st.VirtualIP = vip
			st.Hostname = host
		}
	} else {
		// Fallback to plain output or interface scan.
		if out2, err2 := e.runCLI(tctx, "node"); err2 == nil {
			vip, host := parseNodeText(string(out2))
			st.Online = vip != ""
			st.VirtualIP = vip
			st.Hostname = host
		} else {
			if vip := detectSubnetIP(e.cfg.Subnet); vip != "" {
				st.Online = true
				st.VirtualIP = vip
				st.Detail = "detected virtual interface IP (easytier-cli unavailable)"
			} else {
				st.Detail = err.Error()
				return st, nil
			}
		}
	}

	// 2. Query peers.
	if out, err := e.runCLI(tctx, "-o", "json", "peer"); err == nil {
		st.Peers = parsePeersJSON(out)
	} else if out2, err2 := e.runCLI(tctx, "peer"); err2 == nil {
		st.Peers = parsePeersText(string(out2))
	}

	// If virtual IP wasn't populated from `node`, check the "Local" peer row.
	if st.VirtualIP == "" {
		for _, p := range st.Peers {
			if strings.EqualFold(p.Cost, "local") && p.IP != "" {
				st.VirtualIP = p.IP
				st.Hostname = p.Hostname
				st.Online = true
				break
			}
		}
	}
	return st, nil
}

// BindAddrs returns localhost plus the EasyTier virtual IP (and any safe
// explicit ListenAddrs), strictly excluding public NICs (FR-NET-04).
func (e *EasyTier) BindAddrs(ctx context.Context, port int) ([]string, error) {
	if port <= 0 {
		port = DefaultPort
	}
	addrs := []string{formatHostPort("127.0.0.1", port)}
	if st, err := e.Status(ctx); err == nil && st.VirtualIP != "" && IsSafeBindIP(st.VirtualIP) && hasLocalIP(st.VirtualIP) {
		addrs = append(addrs, formatHostPort(st.VirtualIP, port))
	} else if vip := detectSubnetIP(e.cfg.Subnet); vip != "" && IsSafeBindIP(vip) {
		addrs = append(addrs, formatHostPort(vip, port))
	}
	for _, raw := range e.cfg.ListenAddrs {
		host := raw
		if h, _, err := net.SplitHostPort(raw); err == nil {
			host = h
		}
		if IsSafeBindIP(host) && hasLocalIP(host) {
			addrs = append(addrs, formatHostPort(host, port))
		}
	}
	return dedupStrings(addrs), nil
}

// AdvertiseAddrs returns addresses peers should dial to reach this node.
func (e *EasyTier) AdvertiseAddrs(ctx context.Context, port int) ([]string, error) {
	if port <= 0 {
		port = DefaultPort
	}
	var addrs []string
	if st, err := e.Status(ctx); err == nil && st.VirtualIP != "" && IsSafeBindIP(st.VirtualIP) {
		addrs = append(addrs, formatHostPort(st.VirtualIP, port))
	} else if vip := detectSubnetIP(e.cfg.Subnet); vip != "" {
		addrs = append(addrs, formatHostPort(vip, port))
	}
	for _, raw := range e.cfg.ListenAddrs {
		host := raw
		if h, _, err := net.SplitHostPort(raw); err == nil {
			host = h
		}
		if IsSafeBindIP(host) && !net.ParseIP(host).IsLoopback() {
			addrs = append(addrs, formatHostPort(host, port))
		}
	}
	return dedupStrings(addrs), nil
}

// PeerIPs returns virtual IPs of remote peers seen by EasyTier (FR-NET-05).
func (e *EasyTier) PeerIPs(ctx context.Context) ([]string, error) {
	st, err := e.Status(ctx)
	if err != nil {
		return nil, err
	}
	var ips []string
	for _, p := range st.Peers {
		if p.IP == "" || strings.EqualFold(p.Cost, "local") || p.IP == st.VirtualIP {
			continue
		}
		ips = append(ips, p.IP)
	}
	for _, raw := range e.cfg.RemoteNodes {
		if h, _, err := net.SplitHostPort(raw); err == nil {
			ips = append(ips, h)
		} else if raw != "" {
			ips = append(ips, raw)
		}
	}
	return dedupStrings(ips), nil
}

// ---- EasyTier CLI output parsers ----

func stripCIDR(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '/'); i > 0 {
		s = s[:i]
	}
	return s
}

func parseNodeJSON(data []byte) (vip, host string, ok bool) {
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return "", "", false
	}
	getStr := func(keys ...string) string {
		for _, k := range keys {
			if v, exists := m[k]; exists {
				if s, isStr := v.(string); isStr && s != "" {
					return s
				}
			}
		}
		return ""
	}
	vip = stripCIDR(getStr("ipv4_addr", "virtual_ipv4", "ipv4", "ip"))
	host = getStr("hostname", "node_name")
	return vip, host, vip != "" || host != ""
}

func parseNodeText(text string) (vip, host string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		low := strings.ToLower(line)
		if strings.Contains(low, "virtual ip") || strings.Contains(low, "ipv4") {
			for _, tok := range strings.Fields(line) {
				cand := stripCIDR(strings.Trim(tok, "|,:"))
				if ip := net.ParseIP(cand); ip != nil && ip.To4() != nil {
					vip = ip.String()
				}
			}
		}
		if strings.Contains(low, "hostname") {
			parts := strings.Split(line, "|")
			if len(parts) >= 3 {
				host = strings.TrimSpace(parts[2])
			} else if _, after, ok := strings.Cut(line, ":"); ok {
				host = strings.TrimSpace(after)
			}
		}
	}
	return vip, host
}

func parsePeersJSON(data []byte) []Peer {
	var raw []map[string]any
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	var out []Peer
	for _, m := range raw {
		str := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := m[k]; ok {
					switch x := v.(type) {
					case string:
						if x != "" {
							return x
						}
					case float64:
						return fmt.Sprintf("%.2f", x)
					}
				}
			}
			return ""
		}
		ip := stripCIDR(str("ipv4", "ipv4_addr", "virtual_ipv4", "ip"))
		cost := strings.ToLower(str("cost", "route_cost"))
		switch {
		case strings.Contains(cost, "local") || cost == "0":
			cost = "local"
		case strings.Contains(cost, "p2p") || cost == "1":
			cost = "p2p"
		case cost != "":
			cost = "relay"
		}
		latStr := strings.TrimSuffix(strings.TrimSpace(str("lat_ms", "latency_ms", "latency")), "ms")
		lat, _ := strconv.ParseFloat(latStr, 64)
		out = append(out, Peer{
			Hostname:  str("hostname", "node_name"),
			IP:        ip,
			Cost:      cost,
			LatencyMS: lat,
			Tunnel:    str("tunnel_proto", "tunnel"),
		})
	}
	return out
}

func parsePeersText(text string) []Peer {
	var out []Peer
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, "|") {
			continue
		}
		cols := strings.Split(line, "|")
		var cells []string
		for _, c := range cols {
			c = strings.TrimSpace(c)
			if c != "" {
				cells = append(cells, c)
			}
		}
		if len(cells) < 3 {
			continue
		}
		ip := stripCIDR(cells[0])
		if net.ParseIP(ip) == nil {
			continue // header or separator row
		}
		p := Peer{IP: ip, Hostname: cells[1]}
		cost := strings.ToLower(cells[2])
		switch {
		case strings.Contains(cost, "local"):
			p.Cost = "local"
		case strings.Contains(cost, "p2p"):
			p.Cost = "p2p"
		default:
			p.Cost = "relay"
		}
		if len(cells) >= 4 {
			latStr := strings.TrimSuffix(strings.TrimSpace(cells[3]), "ms")
			p.LatencyMS, _ = strconv.ParseFloat(latStr, 64)
		}
		if len(cells) >= 6 {
			p.Tunnel = cells[5]
		}
		out = append(out, p)
	}
	return out
}

func hasLocalIP(target string) bool {
	want := net.ParseIP(target)
	if want == nil {
		return false
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil && ip.Equal(want) {
				return true
			}
		}
	}
	return false
}

func detectSubnetIP(cidr string) string {
	if cidr == "" {
		return ""
	}
	_, netw, err := net.ParseCIDR(cidr)
	if err != nil {
		return ""
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && netw.Contains(ipn.IP) {
				return ipn.IP.String()
			}
		}
	}
	return ""
}

// ---- EasyTier config generator (`tenrein net init`, FR-NET-02) ----

// InitParams configure EasyTier TOML generation.
type InitParams struct {
	Hostname      string
	NetworkName   string
	NetworkSecret string
	Peers         []string
	DHCP          bool
	IPv4          string // optional static virtual IP, otherwise DHCP
}

// GenerateEasyTierTOML creates credentials if empty and returns the TOML
// configuration plus the resolved InitParams.
func GenerateEasyTierTOML(p InitParams) (string, InitParams, error) {
	if p.Hostname == "" {
		h, _ := os.Hostname()
		h = strings.TrimSuffix(h, ".local")
		if h == "" {
			h = "tenrein-node"
		}
		p.Hostname = h
	}
	if p.NetworkName == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		p.NetworkName = "tenrein-" + hex.EncodeToString(b)
	}
	if p.NetworkSecret == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		p.NetworkSecret = hex.EncodeToString(b)
	}
	if len(p.Peers) == 0 {
		p.Peers = append([]string(nil), DefaultEasyTierPeers...)
	}
	if p.IPv4 == "" {
		p.DHCP = true
	}

	var b strings.Builder
	b.WriteString("# Generated by `tenrein net init`\n")
	fmt.Fprintf(&b, "hostname = %q\n", p.Hostname)
	if p.DHCP {
		b.WriteString("dhcp = true\n")
	} else {
		fmt.Fprintf(&b, "ipv4 = %q\n", p.IPv4)
	}
	b.WriteString("listeners = [\n  \"tcp://0.0.0.0:11010\",\n  \"udp://0.0.0.0:11010\",\n]\n\n")
	b.WriteString("[network_identity]\n")
	fmt.Fprintf(&b, "network_name = %q\n", p.NetworkName)
	fmt.Fprintf(&b, "network_secret = %q\n\n", p.NetworkSecret)
	for _, peer := range p.Peers {
		b.WriteString("[[peer]]\n")
		fmt.Fprintf(&b, "uri = %q\n\n", peer)
	}
	b.WriteString("[flags]\nenable_encryption = true\n")
	return b.String(), p, nil
}

// EasyTierGuide returns platform-specific instructions for running EasyTier.
func EasyTierGuide(configPath string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "EasyTier config written to: %s\n\n", configPath)
	b.WriteString("Start EasyTier:\n")
	switch runtime.GOOS {
	case "darwin":
		fmt.Fprintf(&b, "  sudo easytier-core -c %q\n", configPath)
		b.WriteString("  # Install EasyTier: https://easytier.cn/en/guide/installation.html\n")
	case "windows":
		fmt.Fprintf(&b, "  # Run in an elevated PowerShell:\n  easytier-core.exe -c %q\n", configPath)
		b.WriteString("  # Or install as a service: nssm / easytier-gui\n")
	default:
		fmt.Fprintf(&b, "  sudo easytier-core -c %q\n", configPath)
		b.WriteString("  # Or copy to /etc/easytier/tenrein.conf and enable easytier@tenrein.service\n")
	}
	b.WriteString("\nOn other machines, join the same virtual network with:\n")
	return b.String()
}
