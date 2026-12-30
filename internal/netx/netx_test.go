package netx

import (
	"context"
	"strings"
	"testing"

	"github.com/twisker/tenrein/internal/config"
)

func TestSafeBindIP(t *testing.T) {
	safe := []string{"127.0.0.1", "::1", "10.144.144.2", "192.168.1.10", "172.16.0.5", "100.64.0.1"}
	for _, ip := range safe {
		if !IsSafeBindIP(ip) {
			t.Errorf("expected %s to be safe", ip)
		}
	}
	unsafe := []string{"0.0.0.0", "::", "8.8.8.8", "1.1.1.1", "224.0.0.1", "not-an-ip", ""}
	for _, ip := range unsafe {
		if IsSafeBindIP(ip) {
			t.Errorf("expected %s to be unsafe", ip)
		}
	}
}

func TestParseEasyTierJSONAndText(t *testing.T) {
	et := NewEasyTier(config.Network{Provider: "easytier", Subnet: "10.144.144.0/24"})
	et.runCLI = func(_ context.Context, args ...string) ([]byte, error) {
		switch args[len(args)-1] {
		case "node":
			return []byte(`{"ipv4_addr":"10.144.144.2/24","hostname":"mac-a"}`), nil
		case "peer":
			return []byte(`[
				{"ipv4":"10.144.144.2","hostname":"mac-a","cost":"Local","lat_ms":0},
				{"ipv4":"10.144.144.3","hostname":"win-b","cost":"p2p","lat_ms":12.5,"tunnel_proto":"udp"},
				{"ipv4":"10.144.144.4","hostname":"linux-c","cost":"relay(1)","lat_ms":45.2,"tunnel_proto":"tcp"}
			]`), nil
		}
		return nil, nil
	}

	st, err := et.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Online || st.VirtualIP != "10.144.144.2" || st.Hostname != "mac-a" {
		t.Fatalf("status = %+v", st)
	}
	if len(st.Peers) != 3 || st.Peers[1].Cost != "p2p" || st.Peers[2].Cost != "relay" {
		t.Fatalf("peers = %+v", st.Peers)
	}
	ips, err := et.PeerIPs(context.Background())
	if err != nil || len(ips) != 2 || ips[0] != "10.144.144.3" {
		t.Fatalf("peer ips = %v, %v", ips, err)
	}

	// Plain text table fallback.
	tbl := `
| ipv4           | hostname | cost    | lat_ms | loss_rate | tunnel |
|----------------|----------|---------|--------|-----------|--------|
| 10.144.144.2   | mac-a    | Local   | -      | -         | -      |
| 10.144.144.5   | box-d    | p2p     | 8.4    | 0.0%      | udp    |
`
	peers := parsePeersText(tbl)
	if len(peers) != 2 || peers[1].IP != "10.144.144.5" || peers[1].Cost != "p2p" || peers[1].LatencyMS != 8.4 {
		t.Fatalf("text peers = %+v", peers)
	}
}

func TestGenerateEasyTierTOML(t *testing.T) {
	toml, p, err := GenerateEasyTierTOML(InitParams{Hostname: "devbox"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.NetworkName, "tenrein-") || len(p.NetworkSecret) != 32 {
		t.Fatalf("generated params = %+v", p)
	}
	if !strings.Contains(toml, `network_name = "`+p.NetworkName+`"`) || !strings.Contains(toml, "dhcp = true") {
		t.Fatalf("toml:\n%s", toml)
	}
}
