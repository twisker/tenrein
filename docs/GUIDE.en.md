# TenRein User Guide & Tutorial

> **驽马十驾，功在不舍。** — *Xunzi*
>
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

This guide covers installing, configuring, and using TenRein (CLI alias: `trn`). It documents the current **M1 single-machine loop** and will be updated as M2 (multi-machine decentralized networking) lands.

---

## Contents

1. [Install & Build](#1-install--build)
2. [5-Minute Quickstart](#2-5-minute-quickstart)
3. [Core Concepts & Attach Levels](#3-core-concepts--attach-levels)
4. [Entry-Point Shims](#4-entry-point-shims)
5. [Hooks Integration](#5-hooks-integration)
6. [Interactive TUI Console](#6-interactive-tui-console)
7. [CLI Reference](#7-cli-reference)
8. [Push Notifications](#8-push-notifications)
9. [Configuration Reference (config.toml)](#9-configuration-reference-configtoml)
10. [Custom Adapter Rule Packs](#10-custom-adapter-rule-packs)
11. [Login Service & Operations](#11-login-service--operations)
12. [Troubleshooting](#12-troubleshooting)

---

## 1. Install & Build

Build from source with Go 1.26+ (pure Go, no cgo / C compiler required):

```sh
git clone https://github.com/twisker/tenrein.git
cd tenrein
make build
```

This produces:
- `./bin/tenrein`
- `./bin/trn` (short alias symlink, avoiding Unix `tr`)

Place them on your `PATH`, e.g. `~/.local/bin` or `/usr/local/bin`:

```sh
mkdir -p ~/.local/bin
cp bin/tenrein ~/.local/bin/tenrein
ln -sf ~/.local/bin/tenrein ~/.local/bin/trn
```

Verify:

```sh
trn version
```

---

## 2. 5-Minute Quickstart

### Step 1: Start the node daemon

Run in the foreground to try it out:

```sh
tenrein node run
```

Or install it as a login service (recommended — restarts automatically if it crashes):

```sh
tenrein node install-service
```

- **macOS**: user LaunchAgent at `~/Library/LaunchAgents/dev.tenrein.node.plist`
- **Linux**: `systemd --user` unit at `~/.config/systemd/user/tenrein-node.service`
- **Windows**: logon Scheduled Task (`TenRein Node`) — intentionally not a Windows Service so it shares your user session

### Step 2: Install shims

Wrap the CLI harnesses you use, such as Claude Code and Codex:

```sh
tenrein shim install claude codex
```

Open a new shell (or `source` your shell rc file), then verify:

```sh
tenrein shim doctor
```

Every harness should show `✓` and resolve to `~/.tenrein/bin/...`.

### Step 3 (Recommended): Install hooks

Screen rules detect most states, while native hooks give instant, exact signals:

```sh
tenrein hook install claude
tenrein hook install codex
tenrein hook install gemini
```

> Original config files are backed up to `~/.tenrein/backups/` before any change. Run `tenrein hook uninstall <harness>` to revert cleanly.

### Step 4: Launch harnesses as usual

Start your AI tools exactly as you always do:

```sh
cd ~/work/my-project
claude
```

Terminal rendering, colors, resizing, `Ctrl-C`, and exit codes pass through transparently. Non-interactive invocations (pipes, scripts, `claude -p "..."`) bypass PTY creation automatically.

### Step 5: Monitor and control

Open the interactive console in another terminal:

```sh
trn tui
```

Or use scriptable CLI commands (all support `--json`):

```sh
trn ls                           # list all instances (needs-me first)
trn show claude@my-project       # inspect metadata + live terminal screen
trn approve claude@my-project    # approve a pending permission prompt
trn send claude@my-project "run unit tests next"
trn attach claude@my-project     # live interactive terminal (Ctrl-] to detach)
```

---

## 3. Core Concepts & Attach Levels

### States & Traffic Lights

| State | Light | Meaning | Default Push |
|---|---|---|---|
| `WAITING_APPROVAL` | 🟡 | Waiting for permission approval (command, file edit, etc.) | Yes |
| `WAITING_INPUT` | 🟡 | Waiting for a user answer or plan confirmation | Yes |
| `BLOCKED_QUOTA` | 🔴 (blink) | Usage quota or rate limit reached | Yes |
| `ERROR` | 🔴 | Error detected | Yes |
| `STALLED` | 🟠 | No output for a configured duration | Optional |
| `RUNNING` | 🟢 | Actively working | No |
| `IDLE_DONE` | 🔵 | Turn complete, waiting for next task | Optional |
| `STOPPED` | ⚫ | Process exited (pushed by default on non-zero exit) | Abnormal only |
| `UNKNOWN` | ⚪ | Insufficient signal | No |
| `NODE_OFFLINE` | ⚪ (dashed) | Host node unreachable | Optional |

### Signal Fusion Priority

Signals from multiple sources are fused in priority order:

`hook` (highest) > `api` > `log` > `screen` (debounced, 800 ms default) > `process`

A stronger signal wins immediately and holds for 2 seconds so lagging screen frames do not cause flicker. Lower-priority screen updates arriving during the hold window are queued and applied once the window expires unless superseded.

### Attach Levels (`LVL` column)

- **B (Host-managed)**: launched through the shim. Full control: screen snapshot, approve/deny, send input, interrupt, live attach.
- **C (Hook-only / read-only)**: started outside the shim (or non-interactively) but reported via hooks. Status and summary only; input actions are disabled.

---

## 4. Entry-Point Shims

Shims live in `~/.tenrein/bin/` (Windows: `%APPDATA%\tenrein\bin\`) and are prepended to `PATH`.

```sh
tenrein shim install claude codex agy gemini   # install shims
tenrein shim list                              # list installed shims
tenrein shim doctor                            # check PATH order & binary hash
tenrein shim uninstall codex                   # remove one shim
tenrein shim uninstall                         # remove all shims and revert PATH
```

### Safety & Fail-Open Design

- **Loop protection**: `TENREIN_SHIM_ACTIVE` and `TENREIN_SHIM_USED` prevent nested wrapper scripts from invoking the shim recursively.
- **One-off bypass**: set `TENREIN_DISABLE=1` to run the real executable directly:
  ```sh
  TENREIN_DISABLE=1 claude
  ```
- **Fail-open**: if PTY setup or local IPC fails, TenRein immediately falls back to executing the real binary and logs a warning to `~/.tenrein/logs/host.log`.
- **Windows note**: Windows evaluates the system `PATH` before the user `PATH`. If a harness lives in a system `PATH` directory, `shim install` automatically installs PowerShell profile functions as a fallback and prints instructions for CMD.

---

## 5. Hooks Integration

| Harness | Config file modified | Install | Uninstall |
|---|---|---|---|
| Claude Code | `$CLAUDE_CONFIG_DIR/settings.json` (default `~/.claude/settings.json`) | `tenrein hook install claude` | `tenrein hook uninstall claude` |
| Codex CLI | `$CODEX_HOME/config.toml` (default `~/.codex/config.toml`) | `tenrein hook install codex` | `tenrein hook uninstall codex` |
| Gemini CLI | `~/.gemini/settings.json` | `tenrein hook install gemini` | `tenrein hook uninstall gemini` |

Notes:
- If Codex `config.toml` already defines a custom `notify`, TenRein refuses to overwrite it and asks you to chain them manually.
- `tenrein hook --harness <h>` writes nothing to stdout and never exits non-zero, so it never interferes with the harness.

---

## 6. Interactive TUI Console

Launch with `tenrein tui` (or `trn tui`). Language follows your system locale by default, or pass `--lang`:

```sh
trn tui --lang en
trn tui --lang zh
```

### Layout

- **Left pane**: instance tree grouped by node / project / harness, sorted with **needs-me** (yellow/red) instances at the top.
- **Right pane**: selected instance's status, signal source, working directory & Git branch, one-line summary, and live terminal snapshot.
- **Bottom bar**: keybinding hints, prompt input, or action feedback.

### Keybindings

| Key | Action | Notes |
|---|---|---|
| `↑` / `k`, `↓` / `j` | Move selection | — |
| `a` | Approve | Passes current state revision to prevent double-approval |
| `d` | Deny | Passes current state revision |
| `i` | Input message | Opens bottom input bar (`Enter` to send, `Esc` to cancel) |
| `c` | Continue | Sends the pack's `continue` action |
| `x` | Interrupt | Dangerous action: requires `y` confirmation |
| `t` / `Enter` | Live attach | Full-screen PTY attach; press **`Ctrl-]`** to detach |
| `/` | Filter | Live filter by name, state, or ID |
| `v` | Switch view | Cycles: all (by node) → needs me → by project → by harness |
| `?` | Help | Shows all shortcuts in the status bar |
| `q` / `Ctrl-C` | Quit TUI | Harnesses keep running unaffected |

> `s` (account switch) and `h` (handoff) arrive in v0.2.

---

## 7. CLI Reference

All commands accept `--json` for scripting.

### Fuzzy Instance ID Matching

`<id>` accepts any of:
- Full ID or unique prefix: `a1b2c3d4`, `a1b2`
- Display name: `mac/codex@proj-x`
- Shorthand: `codex@proj-x`, `proj-x`

If multiple instances match and only one is still live, the live one is selected automatically; otherwise TenRein lists the ambiguous candidates.

### Commands

```sh
# List instances (needs-me first)
trn ls [--json]

# Show metadata, state, and screen snapshot (-n adds N scrollback lines)
trn show <id> [-n 50] [--json]

# Send text (appends Enter unless --no-submit is set)
trn send <id> "fix the failing test" [--no-submit] [--force]

# Approve or deny pending permission prompts
trn approve <id> [--rev <n>] [--force]
trn deny <id> [--rev <n>] [--force]

# Send the adapter's continue command
trn continue <id> [--force]

# Interrupt (prompts for confirmation unless -y is given)
trn interrupt <id> [-y]

# Live interactive terminal attach (Ctrl-] to detach)
trn attach <id> [--read-only]

# Stream state transitions in real time
trn watch [--json]

# State transition history (7-day retention by default)
trn history <id> [-n 50] [--json]

# Append-only audit log
trn audit [-n 50] [--json]

# Health check across config, node, shims, and hooks
trn doctor [--json]

# Tail node or host logs
trn logs [-f] [--which node|host]
```

**Exit codes**:
- `0`: success
- `1`: general error
- `2`: node daemon is not running
- `3`: pending approval was already handled (`already handled`)

---

## 8. Push Notifications

Notifications are sent **directly from the node daemon**, even when no TUI or controller is open.

### Adding Channels

```sh
# Bark (iOS)
trn notify add bark --name iphone --url "https://api.day.app/<YOUR_KEY>"

# ntfy
trn notify add ntfy --name phone --url "https://ntfy.sh/<YOUR_TOPIC>" [--token "<TOKEN>"]

# Feishu / Lark bot (with optional signing secret)
trn notify add feishu --name work --url "https://open.feishu.cn/open-apis/bot/v2/hook/<ID>" --secret "<SECRET>"

# WeCom bot
trn notify add wecom --name corp --url "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<KEY>"

# Telegram bot
trn notify add telegram --name tg --token "<BOT_TOKEN>" --chat-id "<CHAT_ID>"

# Generic Webhook (POST JSON)
trn notify add webhook --name custom --url "https://example.com/hook" [--token "<BEARER>"]
```

### Managing & Testing

```sh
trn notify list              # list configured channels and trigger settings
trn notify remove <name>     # remove a channel
trn notify test              # send a test push via the running node
```

> Restart `tenrein node` after editing notification channels.

---

## 9. Configuration Reference (`config.toml`)

Location:
- macOS / Linux: `~/.tenrein/config.toml`
- Windows: `%APPDATA%\tenrein\config.toml`
- Override root directory with `TENREIN_HOME`.

Example:

```toml
[node]
name = "macbook"          # display name (defaults to hostname)
stall_minutes = 10        # minutes without activity before STALLED
history_days = 7          # SQLite state history retention

[host]
scrollback = 5000         # virtual screen scrollback lines
busy_policy = "queue"     # when local user typed within 500ms: queue | reject

[notify]
on = ["WAITING_APPROVAL", "WAITING_INPUT", "BLOCKED_QUOTA", "ERROR", "STOPPED"]
throttle_minutes = 5      # minimum interval per instance+state
quiet_hours = "23:00-08:00"  # quiet window (supports midnight wrap)
include_summary = false   # keep off by default to avoid leaking code snippets
muted = []                # muted instance IDs

[[notify.channels]]
name = "iphone"
type = "bark"
url = "https://api.day.app/your-key"

[ui]
lang = "auto"             # auto | en | zh
```

---

## 10. Custom Adapter Rule Packs

Built-in packs cover `claude`, `codex`, `gemini`, `agy`, and `generic`. Drop `.yaml` files into `~/.tenrein/adapters/` to add new harnesses or override built-in rules.

```sh
trn adapter list                              # list loaded packs
trn adapter test claude sample_screen.txt     # test rules against a file
cat screen.txt | trn adapter test codex -     # test from stdin
trn adapter reload                            # hot-reload packs in the running node
```

Example (`~/.tenrein/adapters/mytool.yaml`):

```yaml
id: mytool
name: My AI CLI
kind: cli
detect:
  shim_names: [mytool]
  process_names: [mytool, mytool.exe]
screen:
  debounce_ms: 800
  summary_ignore:
    - '^\s*─+\s*$'
screen_rules:
  - state: WAITING_APPROVAL
    tail: 20                 # inspect only the last 20 non-empty lines
    any: ['Allow command\?', '\[y/N\]']
  - state: BLOCKED_QUOTA
    tail: 20
    any: ['(?i)rate limit', '\b429\b']
    extract:
      reset_at: '(?i)try again in (?P<v>[^.\n]+)'
  - state: RUNNING
    tail: 15
    any: ['(?i)esc to interrupt']
actions:
  approve: { keys: ["y", "Enter"] }
  deny: { keys: ["n", "Enter"] }
  continue: { text: "continue", submit: true }
  interrupt: { keys: ["Ctrl-C"] }
```

---

## 11. Login Service & Operations

```sh
# Install / remove login service
trn node install-service
trn node uninstall-service

# Tail logs
trn logs -f                  # node log (~/.tenrein/logs/node.log)
trn logs --which host -f     # host log (~/.tenrein/logs/host.log)
```

Data directory (`~/.tenrein/`) layout:
- `config.toml` — configuration
- `adapters/` — user rule packs
- `bin/` — shim entry points
- `run/node.sock`, `run/h/*.sock` — local Unix sockets (`0600` inside `0700`)
- `state.db` — SQLite state history and instance snapshots
- `audit.jsonl` — append-only audit log
- `backups/` — pre-hook-install config backups
- `logs/` — runtime logs

---

## 12. Troubleshooting

**`trn ls` says `node is not running`**
Start the daemon with `trn node run` or register it via `trn node install-service`.

**Started `claude` after installing shims, but `trn ls` is empty**
Run `tenrein shim doctor`:
- If `resolves to` points to the real binary instead of `~/.tenrein/bin/`, open a new shell or ensure `~/.tenrein/bin` appears before nvm / volta / Homebrew in `PATH`.
- Non-interactive invocations (`claude -p ...`, pipes) bypass the host by design and appear read-only only if hooks are installed.

**Remote `approve` fails with `local user is typing`**
To avoid colliding with local keystrokes, remote input waits (or rejects) if local input occurred within 500 ms. Retry or pass `--force`.

**How do I detach from `trn attach`?**
Press **`Ctrl-]`** to detach cleanly while leaving the harness running.

**How do I completely disable TenRein?**
```sh
tenrein shim uninstall
tenrein hook uninstall claude   # repeat for each installed harness
tenrein node uninstall-service
```
