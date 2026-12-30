// Package netx abstracts the decentralized mesh network layer (PRD §7.1).
// EasyTier is the default provider; additional providers (Tailscale, manual
// LAN) implement the same Provider interface (FR-NET-06).
package netx

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/twisker/tenrein/internal/config"
)

// DefaultPort is the default mTLS control port (FR-NET-04).
const DefaultPort = 7433

// Peer is another machine visible on the virtual network.
type Peer struct {
	Hostname  string  `json:"hostname"`
	IP        string  `json:"ip"`
	Cost      string  `json:"cost"` // "local" | "p2p" | "relay"
	LatencyMS float64 `json:"latency_ms"`
	Tunnel    string  `json:"tunnel,omitempty"`
}

// Status summarizes the local machine's virtual network state (FR-NET-03).
type Status struct {
	Provider  string `json:"provider"`
	Online    bool   `json:"online"`
	VirtualIP string `json:"virtual_ip,omitempty"`
	Hostname  string `json:"hostname,omitempty"`
	Peers     []Peer `json:"peers,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// Provider is the pluggable network layer interface (FR-NET-06).
type Provider interface {
	Name() string
	Status(ctx context.Context) (*Status, error)
	// BindAddrs returns host:port addresses that are safe to listen on:
	// the virtual NIC IP (when online) plus localhost — never 0.0.0.0 or a
	// public interface (FR-NET-04).
	BindAddrs(ctx context.Context, port int) ([]string, error)
	// AdvertiseAddrs returns addresses reachable by other nodes in the mesh.
	AdvertiseAddrs(ctx context.Context, port int) ([]string, error)
	// PeerIPs returns candidate virtual IPs of other peers for discovery (FR-NET-05).
	PeerIPs(ctx context.Context) ([]string, error)
}

// ForConfig instantiates the configured network provider.
func ForConfig(cfg config.Network) Provider {
	switch strings.ToLower(cfg.Provider) {
	case "manual":
		return &Manual{ListenAddrs: cfg.ListenAddrs, RemoteNodes: cfg.RemoteNodes}
	default:
		return NewEasyTier(cfg)
	}
}

// IsSafeBindIP reports whether ip is permitted for listening: loopback or
// private/CGNAT/ULA addresses only (never 0.0.0.0, ::, or public IPs).
func IsSafeBindIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// Carrier-grade NAT 100.64.0.0/10 (used by Tailscale / some meshes).
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	return cgnat.Contains(ip)
}

func formatHostPort(ip string, port int) string {
	return net.JoinHostPort(ip, fmt.Sprintf("%d", port))
}

func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// Manual is a simple provider using explicit configured bind IPs (FR-NET-06).
type Manual struct {
	ListenAddrs []string
	RemoteNodes []string
}

func (m *Manual) Name() string { return "manual" }

func (m *Manual) Status(_ context.Context) (*Status, error) {
	return &Status{Provider: "manual", Online: true, Detail: "manual addressing"}, nil
}

func (m *Manual) BindAddrs(_ context.Context, port int) ([]string, error) {
	addrs := []string{formatHostPort("127.0.0.1", port)}
	for _, raw := range m.ListenAddrs {
		host := raw
		if h, _, err := net.SplitHostPort(raw); err == nil {
			host = h
		}
		if IsSafeBindIP(host) {
			addrs = append(addrs, formatHostPort(host, port))
		}
	}
	return dedupStrings(addrs), nil
}

func (m *Manual) AdvertiseAddrs(_ context.Context, port int) ([]string, error) {
	var out []string
	for _, raw := range m.ListenAddrs {
		if _, _, err := net.SplitHostPort(raw); err == nil {
			out = append(out, raw)
		} else if IsSafeBindIP(raw) {
			out = append(out, formatHostPort(raw, port))
		}
	}
	if len(out) == 0 {
		out = append(out, formatHostPort("127.0.0.1", port))
	}
	return dedupStrings(out), nil
}

func (m *Manual) PeerIPs(_ context.Context) ([]string, error) {
	var ips []string
	for _, raw := range m.RemoteNodes {
		if h, _, err := net.SplitHostPort(raw); err == nil {
			ips = append(ips, h)
		} else if raw != "" {
			ips = append(ips, raw)
		}
	}
	return dedupStrings(ips), nil
}
