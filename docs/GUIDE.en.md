# TenRein User Guide & Tutorial (v0.5)

> **驽马十驾，功在不舍。** — *Xunzi*
>
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

This guide covers zero-friction installation, configuring, meshing multiple machines, and operating TenRein (CLI alias: `trn`) for **v0.5 (M1–M6 complete: zero-config setup, decentralized mesh, account switch/handoff, GUI/tray/mobile widgets, remote launch, structured protocols & browser extension)**.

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
10. [Operations: Account Switching, Cross-Harness Handoff & Batch Actions (v0.2)](#10-operations-account-switching-cross-harness-handoff--batch-actions-v02)
11. [DeepSeek Harness, tmux Compatibility & Headless / Detach Mode (v0.2)](#11-deepseek-harness-tmux-compatibility--headless--detach-mode-v02)
12. [GUI Interactive Support, Desktop Console & Hardware Traffic Lights (v0.4)](#12-gui-interactive-support-desktop-console--hardware-traffic-lights-v04)
13. [Complete CLI Reference](#13-complete-cli-reference)
14. [Push Notifications](#14-push-notifications)
15. [Configuration Reference (config.toml)](#15-configuration-reference-configtoml)
16. [Custom Adapter Rule Packs](#16-custom-adapter-rule-packs)
17. [Doctor, Troubleshooting & Uninstall](#17-doctor-troubleshooting--uninstall)

---

## 1. One-Click Zero-Config Install & Harness Self-Installation

### Option A: One-Line Installer (Recommended, Zero Input)

The installer downloads `tenrein`, `trn`, and the platform-native `tenrein-gui-helper` (falling back to building from source automatically if Go is installed), then runs `tenrein setup --yes` — **auto-detecting your hostname, system language, installed CLI harnesses, and hooks, and configuring shims, hooks, and the login daemon with sensible defaults and zero prompts**.

**macOS / Linux:**

```sh
curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
# Multi-machine controller mode (also downloads EasyTier and initializes root key):
curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh -s -- --controller
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
# Multi-machine controller mode:
$env:TENREIN_CONTROLLER="1"; irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
```

### Option B: Let Your AI Harness Manage the Whole Lifecycle (Built-in Agent Skills)

This repo ships bilingual standard Agent Skills compatible with Claude Code, Codex, Antigravity (`agy`), and Gemini CLI. The unified `tenrein` skill is embedded right inside the `tenrein` binary (`tenrein setup --yes` installs it automatically into all detected harnesses, or run `tenrein skill install` anytime):

| Skill | Scope | Files |
|---|---|---|
| ⭐ `tenrein` (Unified, Recommended) | **Full 5-step lifecycle**: one-click install → start & mesh as Main Controller (with backup reminder) → generate 1-line remote invite → remote harness one-step redeem → `whoami` self-awareness (controlled status + controller/remote role) | [EN](../skills/tenrein/SKILL.md) / [中文](../skills/tenrein/SKILL.zh-CN.md) |
| `install-tenrein` | Standalone: zero-friction install & single-machine auto-setup | [EN](../skills/install-tenrein/SKILL.md) / [中文](../skills/install-tenrein/SKILL.zh-CN.md) |
| `tenrein-mesh` | Standalone: mesh networking control (EasyTier background service, custom relays, LAN-only, `NODE_OFFLINE` triage) | [EN](../skills/tenrein-mesh/SKILL.md) / [中文](../skills/tenrein-mesh/SKILL.zh-CN.md) |
| `tenrein-connect` | Standalone: main controller connection, 1-line invite / 2-step pairing, scoped certs & revocation | [EN](../skills/tenrein-connect/SKILL.md) / [中文](../skills/tenrein-connect/SKILL.zh-CN.md) |

#### End-to-End 5-Step Harness Workflow

1. **Install via Skill**: Ask your harness to load `skills/tenrein/SKILL.md` and install TenRein.
2. **Start & Mesh as Main Controller**: Tell a harness on your controller machine *"start TenRein and set up the mesh"* → runs `tenrein setup --yes --controller`, initializes the single `tenrein node` daemon, root key, and EasyTier mesh, and reminds you to back up `root.key.json` and your EasyTier credentials.
3. **Generate One-Line Remote Invite**: Ask the controller harness for a one-line remote join command → runs `tenrein node invite --name <remote-name>`, producing a ready-to-paste harness prompt & `tenrein node redeem TRNINV1-...` command (the root private key never leaves the controller).
4. **One-Step Remote Onboarding**: Paste that line into a remote harness → auto-installs TenRein if missing and runs `tenrein node redeem TRNINV1-...`, setting up EasyTier, leaf certs, roster, shims/hooks, and mTLS daemon automatically.
5. **Self-Awareness & Single-Instance Guarantee**: Any harness can run `tenrein whoami --json` to know whether it is currently controlled by TenRein (`controlled`, `control_mode`, `session_id`) and whether it sits on the Main Controller (`controller`) or a remote machine (`remote_node`). Each machine runs at most one `tenrein node` daemon (enforced by `node.sock` + idempotent `root.key.json`), while any number of stateless UI consoles (`tui`/`desktop`/`web`) can attach simultaneously.

### Option C: Build from Source + Auto-Setup

Requires Go 1.26+ (pure Go, no cgo):

```sh
git clone https://github.com/twisker/tenrein.git
cd tenrein
make build && make helper
./bin/tenrein setup --yes
```

### Adjust Any Inferred Default Anytime

```sh
trn config show
trn config set node.name office-mac
trn config set host.detach_on_hup true
trn config edit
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

### Fast Path: One-Line Zero-Round-Trip Mesh Setup (Recommended)

Instead of configuring EasyTier and exchanging pairing codes manually, run just 3 commands:

```sh
# 1. On your Main Controller (idempotent — preserves any existing root key):
tenrein setup --yes --controller
tenrein key export -o ~/tenrein-root-backup.json    # Back up your root key!

# 2. On your Main Controller, generate a 1-line invite for a remote machine:
tenrein node invite --name worker-1

# 3. Paste the single line (or harness prompt) on the remote machine:
tenrein node redeem TRNINV1-...
```

Verify role & control status anytime with `tenrein whoami` (or `tenrein whoami --json`).

---

### Manual Step-by-Step Setup (Advanced)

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

- **A (Local API)**: web-based harnesses accessed over local HTTP API (e.g. DeepSeek Harness). Supports state sync, message snapshots, approval, and sending messages.
- **B (Host-managed / tmux)**: started via shim or discovered inside an existing tmux pane. Full snapshot, input, approve/deny, and interrupt; host sessions also support live attach and in-place account switching.
- **C (Hook-only / read-only)**: started outside the shim; status and summary only.
- **D (GUI Accessibility / interactive)**: desktop GUI apps (Antigravity, Claude Desktop, ChatGPT Desktop, Codex Desktop) monitored via the native `tenrein-gui-helper` with on-demand screenshots plus remote button clicking and text input (set `[gui] interactive = false` for strict read-only).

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
| `Space` | Toggle mark (`✓`) | Multi-select instances for batch approval (`A`) |
| `a` / `d` | Approve / Deny | Sends state revision for optimistic concurrency |
| `A` (Shift+A) | Batch approve | Approves all marked instances, or all `WAITING_APPROVAL` instances if none marked |
| `i` | Send message | Bottom prompt (`Enter` sends, `Esc` cancels) |
| `c` | Continue | Sends the pack's `continue` action |
| `x` | Interrupt | Requires `y` confirmation |
| `t` / `Enter` | Live attach | Works locally and remotely over mTLS; **`Ctrl-]`** detaches |
| `s` | Switch account | Enter profile name (blank = recommended), confirm `y` to restart in place |
| `h` | Handoff | Enter target harness (e.g. `codex` / `claude`), confirm `y` to spawn background session |
| `/` | Filter | Live filter across node/project/harness/state/ID |
| `v` | Switch view | Cycles: all (by node) → needs me → by project → by harness |
| `?` | Help | Shows shortcuts in the bottom bar |
| `q` / `Ctrl-C` | Quit TUI | Never disturbs running harnesses |

---

## 10. Operations: Account Switching, Cross-Harness Handoff & Batch Actions (v0.2)

### Account Profiles & In-Place Switching (Scenario S3)

Each node maintains local isolated config directories per harness (e.g. `CLAUDE_CONFIG_DIR` for Claude Code, `CODEX_HOME` for Codex). **Credentials remain strictly local and are never transmitted over the network.**

```sh
# 1. Create isolated profiles locally on the node and sign in
tenrein account add claude --name work
tenrein account add claude --name personal

# 2. View profiles & quota availability (recommended ready profiles listed first)
tenrein account list claude [--node mac-a]

# 3. When an instance hits BLOCKED_QUOTA, switch and resume in place inside the same terminal
trn switch mac-a/claude@proj-x personal
# Or omit the profile name to use the node's top recommended available profile:
trn switch mac-a/claude@proj-x

# 4. Remove a profile (--purge also deletes its credential directory)
tenrein account remove claude personal [--purge]
```

> Compliance note: Account switching is strictly manual and user-confirmed — TenRein does not perform unattended auto-rotation. Ensure your usage complies with each provider's Terms of Service.

### Cross-Harness Handoff (Scenario S4)

When all accounts for one harness are out of quota (or you want another tool to take over in the same workspace):

```sh
# Preview the generated task.md
trn handoff mac-a/claude@proj-x --to codex --preview

# Edit task.md in $EDITOR, confirm, and spawn a headless Codex session in the same cwd
trn handoff mac-a/claude@proj-x --to codex --edit [--account work]
```

The handoff bundle is saved under `~/.tenrein/handoffs/<new-session-id>/` with:
- `task.md` — context extracted from recent JSONL transcripts and terminal scrollback;
- `git.txt` — branch, `git status --short`, and `git diff --stat`;
- `context.json` — source node, directory, harness, account, and timestamp metadata.

Attach anytime via `trn attach <new-id>` or `t` in the TUI.

### Batch Operations

```sh
# Approve all waiting instances (or specific IDs / node)
trn batch approve --all-waiting [--node mac-a]
trn batch approve id1 id2 id3

# Deny waiting instances
trn batch deny --all-waiting

# Send the same prompt to multiple idle instances
trn batch send --text "run the full test suite and summarize" --all-idle
```

---

## 11. DeepSeek Harness, tmux Compatibility & Headless / Detach Mode (v0.2)

### DeepSeek Harness (`dsh`) Local API Adapter

`tenrein node` polls `127.0.0.1:3080` every 5 seconds by default (configurable via `[node] dsh_addr`, or set `"off"` to disable). When `npx @deepseek-ai/dsh` is running locally, sessions appear automatically at **attach level A** with message snapshots, approval, and reply support.

### Existing tmux Pane Compatibility Adapter

When `tmux` is installed and `[node] tmux = true` (default), the node discovers recognised CLI harnesses (`claude`, `codex`, `gemini`, `agy`) running in tmux panes outside TenRein's shim, reading state via `capture-pane` and sending actions via `send-keys`.

### Detach & Headless Sessions

- Enable `[host] detach_on_hup = true` in `config.toml` to keep hosted harnesses alive in the background if you close the local terminal window (`SIGHUP`); reconnect anytime with `trn attach <id>`.
- Start a headless managed session directly: `tenrein host --headless --dir /path/to/proj -- claude`.

---

## 12. GUI Interactive Support, Desktop Console & Hardware Traffic Lights (v0.4)

### Interactive Desktop GUI Harnesses (Scenario S7)

TenRein's native `tenrein-gui-helper` (macOS Swift AX / Windows C# UIA / Linux AT-SPI2) supports **state detection, on-demand window screenshots, and remote interactive actions** (approve/deny clicks, typing messages, interrupt):
- Locates buttons or input boxes via the OS accessibility tree using the labels declared in each GUI rule pack (`Allow`, `Accept`, `Approve`, etc.);
- Falls back to window-relative coordinates (`click_rel: [0.85, 0.90]`) when configured and AX lookup does not match;
- Disable interactive GUI actions anytime with `tenrein config set gui.interactive false`.

**Building the native helper (automatically fetched by `install.sh` / `install.ps1`):**
- **macOS / Linux**: `make helper` (produces `bin/tenrein-gui-helper`)
- **Windows**: `dotnet publish helpers/windows/tenrein-gui-helper.csproj -c Release -r win-x64 -o bin/`

**OS permissions (`trn doctor` verifies them automatically):**
- **macOS**: enable **Accessibility** and **Screen & System Audio Recording** in *System Settings → Privacy & Security*.
- **Windows**: UIPI prevents non-elevated helpers from controlling elevated (Administrator) windows.
- **Linux**: Wayland restricts cross-window screenshots and synthetic input; on X11 install `python3-pyatspi`, `wmctrl`, `xdotool`, and ImageMagick `import`.

**On-demand window screenshots:**
```sh
trn show <gui-id> --save-screenshot window.png
```

> **Optional Vision-Model Fallback (off by default)**: configure `[gui] vision_enable = true` and an OpenAI-compatible vision endpoint to classify screenshots when accessibility text is `UNKNOWN` (rate-limited per window, default ≥ 60s).

### Desktop Console, Minimize-to-Tray & Mobile Home-Screen Widget

Crafted in a **refined neo-skeuomorphic tactile design language** (brushed platinum light + obsidian titanium dark themes, porcelain floating windows with 1px hairline borders and soft physical shadows, recessed segmented switches, tactile ceramic keys, and **3D circular illuminated glass traffic-light lamps**):

1. **Standalone Desktop Console & System Tray (`tenrein desktop`)**:
   ```sh
   trn desktop              # Opens desktop console + native system tray
   trn desktop --tray-only  # Starts minimized directly in the system tray
   ```
   - Starts a local loopback multi-node server with a 256-bit random token and launches a standalone chromeless app window.
   - **Minimize to System Tray** (native macOS `NSStatusBar` menu-bar helper `tenrein-tray` built via `make helper` / `make tray`; native Windows `NotifyIcon` built-in with zero extra deps): click **Tray** or close the window to keep TenRein quietly in the tray. The tray menu shows **ONLY each harness's traffic light + Harness name**; clicking any item re-opens the desktop window jumped straight to that harness (`#inst=<id>`).
2. **Mobile Web Console & Home-Screen Traffic-Light Widget (`tenrein web`)**:
   ```sh
   trn web [--port 7435]
   ```
   - Binds only the EasyTier virtual NIC and localhost, printing a terminal QR code plus both console and widget URLs.
   - **Mobile Lights-Only Home-Screen Widget (pure 3D circular traffic lights, zero text clutter; tap any lamp to jump straight to that harness)**:
     - **Lights-Only Signal Bar PWA (`/widget`)**: Pure illuminated 3D glass traffic-light lamps in recessed sockets (`Add to Home Screen` on iOS/Android); tapping any lamp jumps directly to `/ui#inst=<id>`.
     - **Native iOS Home-Screen Widget (Scriptable)**: Tap **Widget** in the top bar → 1-tap copy of `/widget/scriptable.js` and paste into **Scriptable** for a native lights-only iPhone Home Screen widget where every individual lamp deep-links directly to its harness.
     - **Android Home-Screen Widget (KWGT / HTTP Widget)**: Poll `GET /api/widget` for ultra-lightweight JSON containing each item's `light` and deep-link `url`.
3. **Direct Node `/ui` & `/widget`**: mTLS-authenticated devices can visit `https://<node-easytier-ip>:7433/ui` or `/widget` directly.

### Hardware Traffic Lights (ESP32 / Home Assistant / MQTT / WebSocket)

Nodes expose live aggregate status feeds for physical desk indicator lights:
- **HTTP JSON & WebSocket**:
  - Available over mTLS at `GET /v1/lights` and `GET /v1/lights/ws`;
  - For unauthenticated LAN ESP32 devices, bind a private LAN address:
    ```sh
    trn config set lights.listen 192.168.1.10:7436
    ```
    Example payload: `{"node":"mac-a","status":"WAITING_APPROVAL","light":"yellow","blink":false,"needs_me":1,"total":3}` (`blink: true` on `BLOCKED_QUOTA`).
- **Built-in MQTT 3.1.1 Publisher (zero external deps, retained)**:
  ```sh
  trn config set lights.mqtt_broker 192.168.1.5:1883
  trn config set lights.mqtt_topic tenrein/lights
  ```
  Restart the node to push retained JSON updates straight to Mosquitto / Home Assistant / ESP32.

---

## 13. Complete CLI Reference

All commands support `--json`. Instance `<id>` supports fuzzy cross-node matching (`node-b/codex@proj-x`, `codex@proj-x`, or ID prefix).

```sh
# Self-Awareness, Zero-Config Setup, Skills & Configuration
trn whoami                     # Report whether this harness is controlled + controller/remote role
trn setup [--yes] [--detect] [--mesh] [--controller] [--no-skill] [--no-easytier]
trn skill install [--dir <d>]  # Install built-in unified AI harness skill
trn config show | set <key> <value> | edit
trn net install-easytier [--version latest]
trn net install-service | uninstall-service
trn net join-cmd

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
trn node invite [--name <n>] [--ttl 5y] [--addr <ip:port>]
trn node redeem <TRNINV1-...> [--name <n>] [--port <p>]
trn node join [--name <n>] [--port 7434] [--complete <TRNACK1-...>]
trn node approve <TRN1-...> [--addr <ip:port>] [--offline]
trn node list
trn node remove <id|name>

# Instances (routes automatically across all online nodes)
trn ls
trn show <id> [-n 50] [--save-screenshot out.png]
trn send <id> <text...> [--no-submit] [--force]
trn approve <id> [--rev <n>] [--force]
trn deny <id> [--rev <n>] [--force]
trn continue <id> [--force]
trn interrupt <id> [-y]
trn attach <id> [--read-only]
trn watch
trn history <id> [-n 50]
trn audit [--node <name>] [-n 50]

# Account Switching, Cross-Harness Handoff, Remote Launch & Browser Bridge
trn account add <harness> --name <profile> [--env VAR] [--no-login]
trn account list [harness] [--node <name>]
trn account remove <harness> <name> [--purge]
trn switch <id> [profile] [-y]
trn handoff <id> --to <target-harness> [--account <profile>] [--edit] [--preview] [-y]
trn launch <harness> [--node <name>] [--dir <path>] [--protocol pty|acp|claude-json|codex-json] [--prompt <msg>] [-y]
trn browser token              # Print/generate local bearer token for the MV3 browser extension
trn batch approve|deny [--all-waiting] [--node <name>] [id...]
trn batch send --text <msg> [--all-idle] [--node <name>] [id...]

# Shims, Hooks, Adapters, Notifications & Ops
trn shim install <harness...> | uninstall [harness...] | list | doctor
trn hook install <harness> | uninstall <harness>
trn adapter list | test <pack> <file|-> | reload
trn notify add <bark|ntfy|feishu|wecom|telegram|webhook> ... | list | remove <name> | test
trn tui [--lang en|zh]
trn desktop [--no-open]
trn web [--port 7435] [--token <t>] [--no-qr]
trn doctor
trn logs [-f] [--which node|host]
trn uninstall [--purge]
trn version
```

**Exit codes**: `0` success · `1` error · `2` node offline/not running · `3` already handled.

---

## 14. Push Notifications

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

## 15. Configuration Reference (`config.toml`)

Path: `~/.tenrein/config.toml` (Windows: `%APPDATA%\tenrein\config.toml`; override with `TENREIN_HOME`).

```toml
[node]
name = "mac-a"
stall_minutes = 10            # mark RUNNING as STALLED after N quiet minutes (0 disables)
history_days = 7
tmux = true                   # discover existing tmux panes running recognised harnesses
dsh_addr = "127.0.0.1:3080"   # DeepSeek Harness local API address ("off" to disable)

[host]
scrollback = 5000
busy_policy = "queue"         # queue | reject
detach_on_hup = false         # keep running in background if local terminal closes (SIGHUP)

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

[gui]
enabled = true                # auto-enabled when tenrein-gui-helper is installed
interactive = true            # allow GUI button clicks & text typing (false = read-only)
# helper_path = "/path/to/tenrein-gui-helper"
poll_seconds = 5
vision_enable = false         # off by default; optional vision LLM fallback
# vision_url = "https://api.openai.com/v1/chat/completions"
# vision_model = "gpt-4o-mini"
# vision_api_key = "sk-..."
vision_min_seconds = 60       # minimum seconds between vision calls per window

[lights]
# listen = "127.0.0.1:7436"   # optional private LAN HTTP/WS feed for ESP32 lights
# mqtt_broker = "192.168.1.5:1883"
mqtt_topic = "tenrein/lights"
# mqtt_user = ""
# mqtt_pass = ""

[web]
port = 7435                   # default port for `tenrein web`
# token = ""                  # leave empty for a fresh random token on every launch
```

---

## 16. Custom Adapter Rule Packs

Built-in packs: `claude`, `codex`, `gemini`, `agy`, `dsh`, `generic`, plus GUI packs `antigravity-gui`, `claude-desktop`, `chatgpt-desktop`, `codex-desktop`. Place custom `.yaml` files in `~/.tenrein/adapters/` to add harnesses or override built-ins:

```sh
trn adapter list
trn adapter test claude sample.txt
trn adapter reload
```

Packs declare `detect`, `hooks`, `screen`, `screen_rules` (`any`/`all`/`none`/`tail`/`extract`), `actions`, `resume`, `account`, and `handoff`.

---

## 17. Doctor, Troubleshooting & Uninstall

### Diagnostics

```sh
trn tui [--lang en|zh]
trn desktop [--no-open]
trn web [--port 7435] [--token <t>] [--no-qr]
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

---

## 18. Remote Launch, Structured Protocols & Browser Extension (M6 / v0.5)

### Remote Launch (G10)

Launch a new managed AI harness directly on any online remote node (requires `spawn` or `admin` cert scope; restricted to an allowlist of harness names, extensible via `node.launch_allowlist` in `config.toml`):

```sh
trn launch claude --node linux-build --dir /srv/my-app --prompt "Run tests and summarize failures" -y
```

Or click **+ Launch** right in the `trn desktop` / `trn web` top bar to pick the target node, harness, protocol mode, and working directory.

### Structured Protocol Adapters (FR-ADP-08)

Alongside classic PTY hosting, TenRein natively hosts structured stdio JSON / JSON-RPC agents without relying on terminal regexes:

- **ACP (Agent Client Protocol)**: `trn host --protocol acp -- <acp-agent>`
- **Claude Code stream-json**: `trn launch claude --protocol claude-json --dir ~/repo -y -- --output-format stream-json --input-format stream-json`
- **Codex JSONL**: `trn launch codex --protocol codex-json --dir ~/repo -y -- --json`

Structured sessions map directly to `WAITING_APPROVAL`, `RUNNING`, `IDLE_DONE`, and `BLOCKED_QUOTA`, supporting remote approve/deny/send/interrupt identically to PTY sessions.

### Browser Extension for Web AI Harnesses (FR-GUI-08)

Bring open browser tabs for **ChatGPT (`chatgpt.com`), Claude (`claude.ai`), Gemini (`gemini.google.com`), and DeepSeek (`chat.deepseek.com`)** into the same TenRein fleet console, system tray, and mobile lights-only widget:

1. Print your node's local bridge token (bound strictly to `127.0.0.1:7437`, accepting extension origins only):
   ```sh
   tenrein browser token
   ```
2. Open `chrome://extensions` in Chrome / Edge / Brave, enable **Developer mode**, click **Load unpacked**, and select `extensions/browser/`.
3. Open the TenRein extension popup, paste the token, and click **Save & Connect**. Active web AI tabs immediately show up across `trn ls`, `trn tui`, `trn desktop`, and `trn web`.
