# TenRein User Guide & Tutorial (v0.1)

> **驽马十驾，功在不舍。** — *Xunzi*
>
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

This guide covers installing, configuring, meshing multiple machines, and operating TenRein (CLI alias: `trn`) for **v0.1 (M1 single-machine loop + M2 multi-machine decentralized mesh)**.

---

## Contents

1. [Install & Build](#1-install--build)
2. [Single-Machine 5-Minute Quickstart](#2-single-machine-5-minute-quickstart)
3. [Multi-Machine Decentralized Setup (EasyTier + mTLS)](#3-multi-machine-decentralized-setup-easytier--mtls)
4. [Security: Root Key, Scoped Certs & Revocation](#4-security-root-key-scoped-certs--revocation)
5. [Switching Laptops / Adding a New Controller](#5-switching-laptops--adding-a-new-controller)
6. [States & Signal Fusion](#6-states--signal-fusion)
7. [Entry-Point Shims](#7-entry-point-shims)
8. [Hooks Integration](#8-hooks-integration)
9. [Interactive TUI Console](#9-interactive-tui-console)
10. [Complete CLI Reference](#10-complete-cli-reference)
11. [Push Notifications](#11-push-notifications)
12. [Configuration Reference (config.toml)](#12-configuration-reference-configtoml)
13. [Custom Adapter Rule Packs](#13-custom-adapter-rule-packs)
14. [Doctor, Troubleshooting & Uninstall](#14-doctor-troubleshooting--uninstall)

---

## 1. Install & Build

### Option A: One-Line Installer (once a Release is published)

**macOS / Linux:**

```sh
curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
```

Both `tenrein` and its short alias `trn` (avoiding Unix `tr`) are installed.

### Option B: Build from Source

Requires Go 1.26+ (pure Go, no cgo / C compiler):

```sh
git clone https://github.com/twisker/tenrein.git
cd tenrein
make build
```

Copy `./bin/tenrein` and `./bin/trn` onto your `PATH` (e.g. `~/.local/bin`), then verify:

```sh
trn version
```

---

## 2. Single-Machine 5-Minute Quickstart

On a single machine, no keys or networking setup is required:

### Step 1: Start the node daemon

```sh
tenrein node run               # foreground trial
# Or install as a login service (recommended — auto-restarts on crash):
tenrein node install-service
```

- **macOS**: `~/Library/LaunchAgents/dev.tenrein.node.plist`
- **Linux**: `~/.config/systemd/user/tenrein-node.service`
- **Windows**: user logon Scheduled Task `TenRein Node` (not a Windows Service, so it stays in your interactive user session)

### Step 2: Install shims

```sh
tenrein shim install claude codex
```

Open a new terminal (or `source` your rc file) and verify:

```sh
tenrein shim doctor
```

### Step 3 (Recommended): Install hooks

```sh
tenrein hook install claude
tenrein hook install codex
tenrein hook install gemini
```

> Original configs are backed up to `~/.tenrein/backups/` before editing. Revert anytime with `tenrein hook uninstall <harness>`.

### Step 4: Work as usual and control from anywhere

Launch `claude` or `codex` in any project as usual, then open the console:

```sh
trn tui                                   # interactive TUI
trn ls                                    # list instances (needs-me first)
trn show claude@my-project                # inspect state + live screen
trn approve claude@my-project             # approve pending permission prompt
trn send claude@my-project "run unit tests"
trn attach claude@my-project              # live PTY attach (Ctrl-] to detach)
```

---

## 3. Multi-Machine Decentralized Setup (EasyTier + mTLS)

TenRein uses **no central server**: each machine runs its own `tenrein node`, connects over an **EasyTier** virtual mesh (P2P hole-punching with relay fallback), enforces **TLS 1.3 mTLS** on every RPC and WebSocket stream, and binds port `7433/tcp` **only to the EasyTier virtual interface and localhost — never to a public NIC**.

Suppose you have:
- **Controller (Laptop)**: holds the encrypted root key and runs `trn tui`;
- **Node A (macOS)**, **Node B (Windows)**, **Node C (Linux server)**: machines running AI harnesses.

### Step 1: Set up the EasyTier virtual mesh

On your controller, generate EasyTier credentials and config:

```sh
tenrein net init
```

This writes `~/.tenrein/easytier.toml` and prints the exact join command for your other machines:

```sh
tenrein net init --name "tenrein-a1b2c3d4" --secret "<32-char-secret>"
```

Start `easytier-core -c ~/.tenrein/easytier.toml` on every machine (following the platform hints printed by `net init`), then verify:

```sh
tenrein net status
```

Confirm each machine has a virtual IP (e.g. `10.144.144.2`) and sees its peers (`p2p` or `relay`).

> For LAN-only or custom networks without EasyTier, set `[network] provider = "manual"` and `listen_addrs` in `config.toml`.

### Step 2: Initialize the Root Key on your controller

```sh
tenrein key init
```

You will be prompted for a passphrase. This creates:
1. An Ed25519 root key encrypted with scrypt + AES-256-GCM at `~/.tenrein/keys/root.key.json`;
2. Initial signed Roster v1 at `~/.tenrein/roster.json`;
3. An `admin` controller certificate (`device.key` / `device.crt`) for this machine.

Back up your root key offline immediately:

```sh
tenrein key export -o ~/tenrein-root-backup.json
```

### Step 3: Pair each node into the Roster

On **Node A**:

```sh
tenrein node join --name mac-a
```

It displays both a **terminal QR code** and a one-time pairing string (`TRN1-...`) while waiting for approval.

On your **Controller**:

```sh
tenrein node approve TRN1-...
```

After unlocking the root key, the controller signs a node X.509 certificate, increments and re-signs the Roster, delivers the certificate + roster directly to the waiting `node join` process, and pushes the updated roster to existing nodes.

> **Offline pairing fallback**: if the joining node is not directly reachable during approval (or with `--offline`), `approve` prints a `TRNACK1-...` bundle. Complete pairing on the node with `tenrein node join --complete TRNACK1-...`.

### Step 4: Start nodes and control the whole fleet

Start or restart `tenrein node` on Node A, B, and C so mTLS activates:

```sh
tenrein node install-service   # or tenrein node run
```

From your controller:

```sh
tenrein node list              # shows ONLINE / NODE_OFFLINE for every node
tenrein ls                     # aggregates all instances across every node
tenrein tui                    # live multi-node TUI console
```

`trn show`, `trn approve`, `trn send`, `trn interrupt`, and `trn attach` automatically route over mTLS to whichever node hosts the instance. Shutting down your controller never interrupts harnesses or node push notifications.

---

## 4. Security: Root Key, Scoped Certs & Revocation

### Issue Least-Privilege Controller Certificates

Available scopes: `read`, `input`, `approve`, `interrupt`, `account`, `handoff`, `spawn`, `admin`.

```sh
# Read + approve only, restricted to mac-a and win-b, valid for 90 days
tenrein cert issue ipad-mini \
  --scopes read,approve \
  --nodes mac-a,win-b \
  --ttl 90d \
  --out ~/transfer/ipad-mini/
```

List all issued certificates and their status:

```sh
tenrein cert list
```

### Immediate Certificate Revocation

If a controller device is lost or compromised:

```sh
tenrein cert revoke <cert-id>
```

This appends `<cert-id>` to the Roster revocation list, bumps the Roster version, signs it with the root key, and pushes it to every online node (nodes also gossip updates automatically). Revoked certificates are **rejected immediately during the mTLS handshake**, and monotonic version numbers prevent roster rollback attacks.

### Remove a Decommissioned Node

```sh
tenrein node remove <node-id-or-name>
```

Removes the node from the Roster, revokes its node certificate, and syncs the update across remaining nodes.

---

## 5. Switching Laptops / Adding a New Controller

Controllers are completely stateless (scenario S6):

1. Issue a device certificate on the machine holding the root key (or import your root backup on the new laptop with `tenrein key import` and run `tenrein cert issue --install`):
   ```sh
   tenrein cert issue travel-laptop --scopes read,input,approve,interrupt --out /tmp/travel/
   ```
2. Copy `device.key`, `device.crt`, and `root.crt` into `~/.tenrein/keys/` on the new laptop (copying `roster.json` is optional — connecting to **any** online node automatically pulls the latest full Roster).
3. Join the same EasyTier virtual network (`tenrein net init --name ... --secret ...`).
4. Run `trn node list` or `trn tui` — every node and live instance appears immediately.

---

## 6. States & Signal Fusion

### States & Traffic Lights

| State | Light | Meaning | Default Push |
|---|---|---|---|
| `WAITING_APPROVAL` | 🟡 | Waiting for permission approval | Yes |
| `WAITING_INPUT` | 🟡 | Waiting for user input or plan confirmation | Yes |
| `BLOCKED_QUOTA` | 🔴 (blink) | Quota or rate limit hit | Yes |
| `ERROR` | 🔴 | Error detected | Yes |
| `STALLED` | 🟠 | No output/events while `RUNNING` for `stall_minutes` (resumes `RUNNING` when output returns) | Optional |
| `RUNNING` | 🟢 | Actively working | No |
| `IDLE_DONE` | 🔵 | Turn finished, awaiting next prompt | Optional |
| `STOPPED` | ⚫ | Process exited (pushed on non-zero exit) | Abnormal only |
| `UNKNOWN` | ⚪ | Insufficient signal | No |
| `NODE_OFFLINE` | ⚪ (dashed) | Node unreachable; reconnects automatically | — |

### Signal Fusion Priority

`hook` (highest) > `api` > `log` > `screen` (800 ms debounce) > `timer` (stall check) > `process`

Stronger signals hold for 2 seconds to prevent screen-frame flicker; deferred lower-priority updates apply once the hold expires unless superseded.

### Attach Levels (`LVL`)

- **B (Host-managed)**: started via shim; full snapshot, input, approve/deny, interrupt, and live attach.
- **C (Hook-only / read-only)**: started outside the shim; status and summary only.

---

## 7. Entry-Point Shims

```sh
tenrein shim install claude codex agy gemini   # install shims and prepend PATH
tenrein shim list                              # list installed shims
tenrein shim doctor                            # check PATH order, recursion, binary hash
tenrein shim uninstall codex                   # remove one shim
tenrein shim uninstall                         # remove all shims and revert PATH
```

- **One-off bypass**: `TENREIN_DISABLE=1 claude` executes the real binary directly.
- **Non-interactive passthrough**: pipes/scripts (`claude -p ...`) skip PTY creation to preserve exact stdio semantics.
- **Fail-open**: any PTY or IPC error falls back immediately to direct execution.
- **Windows**: detects system-PATH binaries and adds PowerShell profile wrapper functions automatically.

---

## 8. Hooks Integration

| Harness | Config File | Install | Uninstall |
|---|---|---|---|
| Claude Code | `$CLAUDE_CONFIG_DIR/settings.json` (default `~/.claude/settings.json`) | `tenrein hook install claude` | `tenrein hook uninstall claude` |
| Codex CLI | `$CODEX_HOME/config.toml` (default `~/.codex/config.toml`) | `tenrein hook install codex` | `tenrein hook uninstall codex` |
| Gemini CLI | `~/.gemini/settings.json` | `tenrein hook install gemini` | `tenrein hook uninstall gemini` |

---

## 9. Interactive TUI Console

Start with `trn tui` (optional `--lang en` or `--lang zh`). Connects to all nodes in parallel so the first screen appears in under 2 seconds; offline nodes show as `◌ <name> NODE_OFFLINE` and reconnect automatically.

| Key | Action | Notes |
|---|---|---|
| `↑` / `k`, `↓` / `j` | Move selection | — |
| `a` / `d` | Approve / Deny | Sends state revision for optimistic concurrency |
| `i` | Send message | Bottom prompt (`Enter` sends, `Esc` cancels) |
| `c` | Continue | Sends the pack's `continue` action |
| `x` | Interrupt | Requires `y` confirmation |
| `t` / `Enter` | Live attach | Works locally and remotely over mTLS; **`Ctrl-]`** detaches |
| `/` | Filter | Live filter across node/project/harness/state/ID |
| `v` | Switch view | Cycles: all (by node) → needs me → by project → by harness |
| `?` | Help | Shows shortcuts in the bottom bar |
| `q` / `Ctrl-C` | Quit TUI | Never disturbs running harnesses |

---

## 10. Complete CLI Reference

All commands support `--json`. Instance `<id>` supports fuzzy cross-node matching (`node-b/codex@proj-x`, `codex@proj-x`, or ID prefix).

```sh
# Keys & Certificates
trn key init [--no-passphrase] [--passphrase <p>] [--force]
trn key export [-o backup.json]
trn key import <backup.json> [--force]
trn cert issue <device> --scopes read,approve [--nodes A,B] [--ttl 90d] [--out dir] [--install]
trn cert list
trn cert revoke <cert-id>

# Mesh Network
trn net init [--name <net>] [--secret <sec>] [--peer <uri>...] [--ipv4 <ip>]
trn net status

# Node Management
trn node run [-v]
trn node install-service | uninstall-service
trn node join [--name <n>] [--port 7434] [--complete <TRNACK1-...>]
trn node approve <TRN1-...> [--addr <ip:port>] [--offline]
trn node list
trn node remove <id|name>

# Instances (routes automatically across all online nodes)
trn ls
trn show <id> [-n 50]
trn send <id> <text...> [--no-submit] [--force]
trn approve <id> [--rev <n>] [--force]
trn deny <id> [--rev <n>] [--force]
trn continue <id> [--force]
trn interrupt <id> [-y]
trn attach <id> [--read-only]
trn watch
trn history <id> [-n 50]
trn audit [--node <name>] [-n 50]

# Shims, Hooks, Adapters, Notifications & Ops
trn shim install <harness...> | uninstall [harness...] | list | doctor
trn hook install <harness> | uninstall <harness>
trn adapter list | test <pack> <file|-> | reload
trn notify add <bark|ntfy|feishu|wecom|telegram|webhook> ... | list | remove <name> | test
trn doctor
trn logs [-f] [--which node|host]
trn uninstall [--purge]
trn version
```

**Exit codes**: `0` success · `1` error · `2` node offline/not running · `3` already handled.

---

## 11. Push Notifications

Notifications are pushed **directly from each node**, independent of whether a controller is online:

```sh
trn notify add bark --name iphone --url "https://api.day.app/<YOUR_KEY>"
trn notify add ntfy --name phone --url "https://ntfy.sh/<YOUR_TOPIC>" [--token "<TOKEN>"]
trn notify add feishu --name work --url "https://open.feishu.cn/open-apis/bot/v2/hook/<ID>" --secret "<SECRET>"
trn notify add wecom --name corp --url "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<KEY>"
trn notify add telegram --name tg --token "<BOT_TOKEN>" --chat-id "<CHAT_ID>"
trn notify add webhook --name custom --url "https://example.com/hook" [--token "<BEARER>"]

trn notify list
trn notify test
```

> Restart `tenrein node` after changing notification channels.

---

## 12. Configuration Reference (`config.toml`)

Path: `~/.tenrein/config.toml` (Windows: `%APPDATA%\tenrein\config.toml`; override with `TENREIN_HOME`).

```toml
[node]
name = "mac-a"
stall_minutes = 10            # mark RUNNING as STALLED after N quiet minutes (0 disables)
history_days = 7

[host]
scrollback = 5000
busy_policy = "queue"         # queue | reject

[network]
provider = "easytier"         # easytier | manual
port = 7433                   # mTLS port (binds virtual NIC + localhost only)
network_name = "tenrein-xxxx"
network_secret = "..."
peers = ["tcp://public.easytier.cn:11010"]
subnet = "10.144.144.0/24"
# listen_addrs = ["192.168.1.10"]      # optional: explicit private IP for manual/LAN mode
# remote_nodes = ["192.168.1.20:7433"] # optional: seed addresses for controller discovery

[notify]
on = ["WAITING_APPROVAL", "WAITING_INPUT", "BLOCKED_QUOTA", "ERROR", "STOPPED"]
throttle_minutes = 5
quiet_hours = "23:00-08:00"
include_summary = false       # off by default to prevent code leakage in pushes
muted = []

[ui]
lang = "auto"                 # auto | en | zh
```

---

## 13. Custom Adapter Rule Packs

Built-in packs: `claude`, `codex`, `gemini`, `agy`, `generic`. Place custom `.yaml` files in `~/.tenrein/adapters/` to add harnesses or override built-ins:

```sh
trn adapter list
trn adapter test claude sample.txt
trn adapter reload
```

Packs declare `detect`, `hooks`, `screen`, `screen_rules` (`any`/`all`/`none`/`tail`/`extract`), `actions`, `resume`, `account`, and `handoff`.

---

## 14. Doctor, Troubleshooting & Uninstall

### Diagnostics

```sh
trn doctor
```

Checks version, config, local node, PKI keys/certs, Roster, EasyTier network, rule packs, shims, and hooks in one shot.

### Common Issues

- **`node is not running`**: run `trn node run` or `trn node install-service`.
- **Shim installed but instances do not appear**: run `tenrein shim doctor` and open a fresh shell.
- **Remote node shows `NODE_OFFLINE`**: check `tenrein net status` on both machines, confirm the virtual IPs are reachable, and verify the node finished `tenrein node join` and restarted `tenrein node`.
- **Detach from live terminal**: press **`Ctrl-]`**.
- **Lost controller device**: run `tenrein cert list` and `tenrein cert revoke <id>`.

### Clean Uninstall

```sh
tenrein uninstall           # reverts PATH, removes shims, hooks, and service (keeps ~/.tenrein)
tenrein uninstall --purge   # also deletes ~/.tenrein (keys, roster, config, history)
```
