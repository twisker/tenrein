---
name: tenrein-mesh
description: Configure, manage, and troubleshoot TenRein's decentralized mesh network (EasyTier virtual mesh or manual LAN mode). Automates EasyTier binary download, easytier.toml and config.toml generation, background system service setup, custom/self-hosted bootstrap peers, LAN-only switching, and P2P/relay diagnostics with minimal user input.
---

# TenRein Mesh Networking Control Skill

Use this skill whenever the user asks to **set up multi-machine networking, create or join an EasyTier mesh, add a self-hosted relay peer, switch to LAN-only mode, install EasyTier as a background service, or troubleshoot connectivity / `NODE_OFFLINE`** in TenRein.

> Related skills:
> - Installing TenRein itself: `skills/install-tenrein/SKILL.md`
> - Pairing nodes & connecting to the main controller: `skills/tenrein-connect/SKILL.md`

## Core Rules

1. **Zero unnecessary prompts**: Auto-detect OS, arch, hostname, and whether EasyTier is installed. Use sane defaults (`dhcp = true`, `port = 7433`, `subnet = "10.144.144.0/24"`, default public peer `tcp://public.easytier.cn:11010`).
2. **Only ask strictly required info**:
   - Joining an existing mesh: ask ONLY for `network_name` and `network_secret` (unless already provided or readable from another machine via `tenrein net join-cmd`).
   - Creating a new mesh: **0 questions required** — generate random secure credentials automatically.
   - Switching to LAN-only manual mode: auto-detect the machine's private LAN IP (`192.168.x.x` / `10.x.x.x`) and configure it automatically.
3. **Security invariant**: NEVER configure `0.0.0.0` or a public IP in `listen_addrs`. TenRein must bind only the EasyTier virtual NIC, private LAN IP, and `127.0.0.1`.

---

## Workflow 1: Create a New EasyTier Mesh (First Machine)

1. Ensure EasyTier is installed (downloads automatically if missing):
   ```sh
   tenrein net install-easytier --json
   ```
2. Generate random network credentials + `~/.tenrein/easytier.toml` + wire into `~/.tenrein/config.toml`:
   ```sh
   tenrein net init --json
   ```
   *(If the user provided a custom self-hosted relay URI, pass `--peer tcp://my-relay.example.com:11010`.)*
3. Register & start EasyTier as a background system service:
   ```sh
   tenrein net install-service
   ```
   - On macOS/Linux, if not running as root, this prints the exact one-line `sudo` command to activate the LaunchDaemon / systemd unit — run it (or ask the user to approve the single `sudo` command).
   - On Windows, run from an elevated PowerShell so the startup task registers immediately.
4. Verify online status & virtual IP:
   ```sh
   tenrein net status --json
   ```
5. Print the one-line command for other machines to join this exact mesh:
   ```sh
   tenrein net join-cmd
   ```

---

## Workflow 2: Join an Existing EasyTier Mesh (Additional Nodes or Controllers)

1. Ensure EasyTier is installed:
   ```sh
   tenrein net install-easytier --json
   ```
2. Configure `easytier.toml` and `config.toml` using the existing network identity:
   ```sh
   tenrein net init --name "<NETWORK_NAME>" --secret "<NETWORK_SECRET>" [--peer "<CUSTOM_PEER>"] --json
   ```
3. Install & start EasyTier background service:
   ```sh
   tenrein net install-service
   ```
4. Wait 3–5 seconds, then verify peer connectivity:
   ```sh
   tenrein net status --json
   ```
   Confirm `online: true`, a non-empty `virtual_ip`, and that the other machine appears in `peers` (`p2p` or `relay`).
5. **Next step**: Automatically continue with `skills/tenrein-connect/SKILL.md` to pair this machine with the main controller!

---

## Workflow 3: Switch to Pure LAN / Manual Mode (No EasyTier)

Use when all machines share a local network, VPN (WireGuard/Tailscale/ZeroTier), or corporate intranet:

1. Detect the local private IP (e.g. `192.168.1.10` or `100.x.y.z`).
2. Update TenRein config automatically:
   ```sh
   tenrein config set network.provider manual
   ```
   And add `listen_addrs = ["<PRIVATE_IP>"]` (plus optional `remote_nodes = ["<PEER_IP>:7433"]` on controllers) in `~/.tenrein/config.toml`.
3. Restart `tenrein node` and verify with `tenrein doctor --json`.

---

## Workflow 4: Troubleshoot `NODE_OFFLINE` or High Latency

1. Run `tenrein net status --json` and `tenrein doctor --json`.
2. Check:
   - Is EasyTier `online: true`? If not, check service status / `~/.tenrein/logs/easytier.log`.
   - Are peers connecting via `relay` with high latency, or missing? Add an extra bootstrap peer (`--peer`) or point directly to one reachable node's public/LAN IP as peer.
   - Did the node restart `tenrein node` AFTER EasyTier came online so it bound the virtual NIC IP on port `7433`? If not, restart `tenrein node` (nodes automatically publish updated `AddrClaim`s when IPs change).
   - Check firewall rules allowing `7433/tcp` on the EasyTier virtual interface (`utun*` / `easytier*`).
