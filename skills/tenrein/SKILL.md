---
name: tenrein
description: >
  End-to-end TenRein (十驾) skill for AI harnesses: zero-config installation,
  initializing this machine as the Main Controller & EasyTier mesh hub (with
  credential backup reminders), generating a single-line remote invite command
  so another harness joins the mesh in one step, redeeming an invite on a remote
  machine, self-detecting whether this harness is currently controlled by TenRein
  and on the controller or a remote node, and controlling the fleet.
---

# TenRein (十驾) — Unified Harness Skill

> 驽马十驾，功在不舍。
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

This single skill handles the entire TenRein lifecycle for any AI harness (Claude Code, Codex CLI, Gemini CLI, Antigravity, etc.).

## Core Principles

1. **Zero unnecessary questions**: Auto-detect OS, arch, hostname, language, installed harnesses, and EasyTier; accept sensible defaults with `--yes`. Everything can be changed later via `tenrein config set <key> <value>`.
2. **One daemon per machine, one root key per fleet**:
   - Each machine runs **at most one** `tenrein node` daemon (enforced by `~/.tenrein/run/node.sock`). Re-running setup never clobbers an existing root key.
   - Multiple UI/CLI views (`trn tui`, `trn desktop`, `trn web`, `trn ls`) can attach simultaneously because they are stateless clients.
3. **Never leak the root private key**: `root.key.json` stays on the Main Controller machine only. Remote invites (`TRNINV1-...`) contain only a pre-signed leaf node certificate and EasyTier network credentials — never the root key.

---

## Scenario 1: Install TenRein (One-Click Zero-Config)

When the user asks you to install TenRein:

1. Check if `tenrein` is already installed:
   ```bash
   command -v tenrein && tenrein version
   ```
2. If not installed, install automatically (detects OS/arch, installs `tenrein`, `trn` symlink, and `tenrein-gui-helper`):
   - **macOS / Linux**:
     ```bash
     curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
     ```
   - **Windows (PowerShell)**:
     ```powershell
     irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
     ```
   - *Fallback (if building from a local checkout)*: `make build && make install` (or `go install github.com/twisker/tenrein/cmd/tenrein@latest`).
3. Run zero-config auto-setup (detects harnesses, installs shims, hooks, unified skill, and login daemon):
   ```bash
   tenrein setup --yes --json
   ```
4. Report what was installed in plain language (shims, hooks, service, config path) and remind the user they can tweak any default anytime via `tenrein config show` / `tenrein config set`.

---

## Scenario 2: Start TenRein & Build the Mesh as Main Controller

When the user says *"start TenRein and set up the mesh"* / *"开启 TenRein 并组网"* on the machine they want to be the **Main Controller**:

1. Ensure `tenrein` is installed (run Scenario 1 step 2 if missing).
2. Check current state first so we don't duplicate or confuse roles:
   ```bash
   tenrein whoami --json
   ```
3. Run controller + mesh initialization (idempotent — safe to re-run; never overwrites an existing `root.key.json`):
   ```bash
   tenrein setup --yes --controller --json
   ```
   This single command automatically:
   - Generates the fleet Ed25519 root key (`root.key.json`), admin controller cert (`device.crt`), and the controller's own node cert (`node.crt`) registered in signed `roster.json`.
   - Downloads & installs EasyTier (`easytier-core` + `easytier-cli`), writes `easytier.toml` with a random high-entropy network name/secret, and registers the EasyTier background service.
   - Installs shims, hooks, the `tenrein` skill, and starts the single `tenrein node` daemon.
4. Verify the daemon and mesh status:
   ```bash
   tenrein whoami --json
   tenrein net status --json
   ```
   *(If `easytier_online` is false and the EasyTier service requires elevation on macOS/Linux, tell the user the exact one-line command: `sudo tenrein net install-service` or run `tenrein net status`.)*
5. **MANDATORY — Remind the user to back up private credentials**:
   Always clearly display and advise the user to store these two secrets safely offline (e.g. password manager):
   - **Root trust key**: `~/.tenrein/keys/root.key.json` (can be exported encrypted with `tenrein key export -o ~/tenrein-root-backup.json`). Losing it means you cannot add/revoke machines without re-initializing the fleet.
   - **EasyTier mesh credentials**: `network_name` and `network_secret` from `easytier.toml` (only needed to re-create the virtual LAN).
   - **Single-instance note**: Confirm that this machine is now the Main Controller running a single `tenrein node` daemon.

---

## Scenario 3: Generate a One-Line Invite for a Remote Machine / Harness

When the user on the **Main Controller** asks to connect a remote machine or generate a one-line join command:

1. Verify this machine is the Main Controller (`tenrein whoami --json` -> `machine_role == "controller"`). If not, inform the user this command must run on the Main Controller holding `root.key.json`.
2. Generate the zero-round-trip invite (pick a short friendly name if the user gave one, otherwise omit `--name` for an automatic name):
   ```bash
   tenrein node invite --name <remote-name> --json
   ```
3. Give the user **both** clean options from the JSON output:
   - **One-line prompt to paste into the remote AI harness** (`harness_prompt`) — the remote harness will install TenRein if needed and redeem the invite automatically.
   - **Direct shell one-liner** (`command`: `tenrein node redeem TRNINV1-...`) — if they prefer pasting straight into a terminal.
4. Remind the user:
   - Treat the invite string as a private one-time credential (it grants that node membership in the mesh, though it does **not** contain the root key).
   - They can revoke this node anytime with `tenrein node remove <node_id>`.

---

## Scenario 4: Join a Remote Machine to the Main Controller (Redeem Invite)

When a user pastes a `TRNINV1-...` invite code (or asks you to join a controller's mesh):

1. Check if `tenrein` is installed; if not, install it first using Scenario 1 step 2.
2. Redeem the invite in one step:
   ```bash
   tenrein node redeem <TRNINV1-...> --json
   ```
   This automatically installs `node.key`, `node.crt`, `root.crt`, signed `roster.json`, writes `easytier.toml`, installs & starts EasyTier, configures shims/hooks/skills, and starts the single `tenrein node` mTLS daemon.
3. Verify and report status:
   ```bash
   tenrein whoami --json
   ```
   Confirm to the user that:
   - `machine_role` is `remote_node`
   - `node_running` is `true`
   - New harness sessions on this machine will automatically appear on the Main Controller (`trn ls` / `trn tui` / `trn desktop` / `trn web`).

---

## Scenario 5: Self-Awareness (Am I Controlled? Controller or Remote?)

Whenever the user asks — or before you perform fleet-level actions — check your own TenRein status:

```bash
tenrein whoami --json
```

Interpret the JSON fields clearly for the user:

| Field | Meaning |
|---|---|
| `controlled` | `true` if **this harness process** is currently hosted/managed by TenRein (`control_mode`: `"host"` via PTY or `"tmux"`). `false` means this session was launched directly outside TenRein. |
| `session_id` | The TenRein host session ID controlling this harness (if `controlled == true`). |
| `machine_role` | `"controller"` = **Main Controller** (holds `root.key.json`, can issue invites & revoke certs); `"remote_node"` = **Remote Worker Node** joined to a controller's mesh; `"secondary_controller"` = laptop/phone with a delegated device cert; `"standalone"` = local-only single machine. |
| `node_running` | Whether the single `tenrein node` daemon is running on this machine. |
| `easytier_online` / `virtual_ip` | EasyTier mesh connectivity and virtual IP. |
| `mesh_nodes` | Known nodes in the signed Roster. |

---

## Everyday Fleet Control Commands

- List all harnesses across all machines: `tenrein ls` (or `trn ls --json`)
- Open interactive TUI / Desktop / Mobile Web: `trn tui` | `trn desktop` | `trn web`
- Approve / deny / send input to a waiting harness: `trn approve <target>`, `trn deny <target>`, `trn send <target> "<text>"`
- Check connected machines: `tenrein node list`
- Remove a machine or revoke a cert: `tenrein node remove <node_id>` | `tenrein cert revoke <cert_id>`
- Install/refresh this skill into all detected harnesses: `tenrein skill install`
- View or change any default setting: `tenrein config show` | `tenrein config set <key> <value>`
