package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/host"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/shim"
)

// SelfStatus describes how the current process and machine relate to TenRein.
// Any AI harness can run `tenrein whoami --json` to know whether it is being
// controlled by TenRein and whether it sits on the main controller or a remote node.
type SelfStatus struct {
	Controlled     bool     `json:"controlled"`
	ControlMode    string   `json:"control_mode"` // "host" | "tmux" | "hook" | "none"
	SessionID      string   `json:"session_id,omitempty"`
	MachineRole    string   `json:"machine_role"` // "controller" | "remote_node" | "secondary_controller" | "standalone"
	NodeRunning    bool     `json:"node_running"`
	NodeID         string   `json:"node_id,omitempty"`
	NodeName       string   `json:"node_name"`
	EasyTierOnline bool     `json:"easytier_online"`
	VirtualIP      string   `json:"virtual_ip,omitempty"`
	RosterVersion  uint64   `json:"roster_version,omitempty"`
	MeshNodes      []string `json:"mesh_nodes,omitempty"`
	Shims          []string `json:"shims,omitempty"`
	RootKeyPath    string   `json:"root_key_path,omitempty"`
}

func computeWhoami() SelfStatus {
	cfg, _ := config.Load()
	st := SelfStatus{
		ControlMode: "none",
		MachineRole: "standalone",
		NodeName:    cfg.Node.Name,
		Shims:       shim.List(paths.ShimDir()),
	}

	// 1. Detect whether the calling harness process is currently controlled.
	if sid := os.Getenv(host.EnvSession); sid != "" {
		st.Controlled = true
		st.ControlMode = "host"
		st.SessionID = sid
	} else if os.Getenv("TMUX") != "" {
		st.ControlMode = "tmux"
		st.Controlled = true
	}

	// 2. Detect machine role: controller (holds root key) vs remote_node vs secondary_controller vs standalone.
	_, hasRootKey := os.Stat(paths.RootKeyFile())
	_, hasNodeCert := os.Stat(paths.NodeCertFile())
	_, hasDevCert := os.Stat(paths.DeviceCertFile())
	switch {
	case hasRootKey == nil:
		st.MachineRole = "controller"
		st.RootKeyPath = paths.RootKeyFile()
	case hasNodeCert == nil:
		st.MachineRole = "remote_node"
	case hasDevCert == nil:
		st.MachineRole = "secondary_controller"
	default:
		st.MachineRole = "standalone"
	}

	// 3. Query local node daemon.
	c := client.Local()
	if c.Alive() {
		st.NodeRunning = true
		ctx, cancel := ctxTimeout()
		if info, err := c.Info(ctx); err == nil {
			st.NodeID = info.ID
			st.NodeName = info.Name
		}
		cancel()
	}

	// 4. Roster & EasyTier network status.
	if rb, err := pki.LoadRosterBundle(paths.RosterFile()); err == nil && rb.Roster.Version > 0 {
		st.RosterVersion = rb.Roster.Version
		for _, n := range rb.Roster.Nodes {
			st.MeshNodes = append(st.MeshNodes, n.Name+"("+n.ID+")")
		}
	}
	ctx, cancel := ctxTimeout()
	if ns, err := netx.ForConfig(cfg.Network).Status(ctx); err == nil && ns != nil {
		st.EasyTierOnline = ns.Online
		st.VirtualIP = ns.VirtualIP
	}
	cancel()

	return st
}

func whoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "whoami",
		Aliases: []string{"status"},
		Short:   "Report whether this harness is controlled by TenRein and whether this machine is the main controller or a remote node",
		Run: func(cmd *cobra.Command, args []string) {
			st := computeWhoami()
			if jsonOut {
				printJSON(st)
				return
			}
			ctrlStr := "no (unmanaged)"
			if st.Controlled {
				ctrlStr = fmt.Sprintf("yes (mode=%s", st.ControlMode)
				if st.SessionID != "" {
					ctrlStr += ", session=" + st.SessionID
				}
				ctrlStr += ")"
			}
			fmt.Printf("controlled:   %s\n", ctrlStr)
			fmt.Printf("machine role: %s\n", st.MachineRole)
			fmt.Printf("node daemon:  running=%v  name=%s", st.NodeRunning, st.NodeName)
			if st.NodeID != "" {
				fmt.Printf("  id=%s", st.NodeID)
			}
			fmt.Println()
			fmt.Printf("network:      online=%v  ip=%s\n", st.EasyTierOnline, orDash(st.VirtualIP))
			if st.RosterVersion > 0 {
				fmt.Printf("roster:       v%d (%s)\n", st.RosterVersion, strings.Join(st.MeshNodes, ", "))
			}
			if len(st.Shims) > 0 {
				fmt.Printf("shims:        %s\n", strings.Join(st.Shims, ", "))
			}
		},
	}
}
