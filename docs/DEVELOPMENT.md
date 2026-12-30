# Development notes

## Layout

```text
cmd/tenrein/          entry point: argv[0] dispatch (tenrein/trn vs. shim names)
internal/
  launcher/           shim entry: hosted vs. direct exec, fall back on any failure
  shim/               real-binary lookup (PATH/PATHEXT), install/uninstall/doctor, PATH editing
  host/               managed PTY session: passthrough, vt screen, rules, injection, session socket
  ptyx/               PTY abstraction (creack/pty on Unix, ConPTY via go-pty on Windows)
  node/               daemon: host discovery, hook ingestion, fusion, actions, JSON-RPC API
  state/              unified state machine, multi-source fusion, debouncer
  rulepack/           YAML rule packs (+ built-ins in rulepack/builtin)
  hook/               `tenrein hook` receiver and per-harness installers
  store/              SQLite (pure Go): state history, append-only audit, instances
  notify/             Bark / ntfy / Feishu / WeCom / Telegram / webhook, throttle, quiet hours
  client/             controller-side API client & multi-node Pool (local socket + remote mTLS)
  pki/                Ed25519 root key (scrypt+AES-GCM), X.509 certs + claims, signed roster, mTLS, QR pairing
  netx/               pluggable mesh network provider (EasyTier default + manual LAN), safe bind IP checks
  account/            local per-harness isolated profiles & quota cooldown ranking (credentials never leave node)
  handoff/            cross-harness handoff bundle builder (task.md, git.txt, context.json)
  gui/                stdio JSON client for tenrein-gui-helper (read + interactive click/type/key) + vision fallback
  lights/             hardware traffic-light feeds: HTTP JSON, WebSocket push, zero-dep MQTT 3.1.1 publisher
  webui/              embedded responsive console (mobile card view + desktop split-pane for `tenrein desktop`)
  tui/, i18n/         multi-node Bubble Tea console (switch/handoff/multi-select batch), zh/en strings
helpers/
  macos/              native Swift tenrein-gui-helper (AXUIElement + CGWindowList + screencapture + CGEvent)
  windows/            native C# .NET 8 tenrein-gui-helper (UI Automation + PrintWindow + SendKeys + UIPI check)
  linux/              Go tenrein-gui-helper (AT-SPI2 via pyatspi + X11 wmctrl/import/xdotool + Wayland notes)
skills/
  install-tenrein/    standard Agent Skill (EN + ZH) enabling AI harnesses to self-install & auto-configure TenRein
  localipc/           HTTP + WebSocket over a user-only Unix socket
  proto/              wire types and JSON-RPC envelope
test/e2e/             builds the binary and drives node + host through a real PTY
```

## How the single-machine loop works (M1)

1. `claude` resolves to `~/.tenrein/bin/claude` → symlink to `tenrein`.
2. The launcher finds the real `claude` further down PATH. Without a TTY it
   `exec`s the real program directly. Otherwise it runs `host.Run`.
3. The host starts the child in a PTY and mirrors output to the terminal and a
   `vt` emulator. It evaluates the rule pack on the virtual screen (with
   debouncing) and serves `run/h/<id>.sock` (`/info /snapshot /input /events /attach`).
4. The node scans `run/h/`, follows each host's `/events`, merges in hook events
   (correlated through `TENREIN_SESSION_ID`, which the host exports to the harness),
   and serves `run/node.sock` (`/v1/rpc`, `/v1/ws`, `/v1/attach`, `/v1/hook`).
5. CLI and TUI are clients of `node.sock`.

### State fusion

Hooks are edge-triggered and authoritative. Screen rules are level-based and
can lag. A higher-priority source wins immediately. A lower-priority report
only wins once the current state is older than the hold window (2 s). If it
arrives inside the window, it is kept as *pending* and applied when the window
ends, unless a newer accepted report replaces it. Actions such as approve set a
provisional `RUNNING` (source `api`), so a second controller gets
`already handled` (FR-ACT-10).

## Decisions and deviations from the PRD

| Topic | Decision |
|---|---|
| Local IPC on Windows | AF_UNIX sockets (Windows 10 1803+, below the PRD's 1809 minimum) in the user-only TenRein directory, not named pipes. This keeps one code path. Named pipes with an explicit SID ACL can be added later if needed. |
| `vt` emulator | `github.com/charmbracelet/x/vt` v0.1.2. Upstream marks it deprecated in favour of `charm.land/cvt`, so plan a migration. |
| Claude `PermissionRequest` hook | Not installed. Older Claude Code versions reject unknown hook events, so `Notification:permission_prompt` is used instead. |
| License | The repo uses MIT (existing `LICENSE`). The PRD suggests Apache-2.0, so the owner needs to decide. |
| Go version | `go.mod` requires Go 1.26 (raised by dependencies). |

## Testing

```sh
go test ./...            # unit + e2e (e2e needs bash; skipped on Windows)
go test -short ./...     # skip e2e
```

Some tests open loopback TCP or Unix sockets. Restricted sandboxes may block them.

## Next (M6, v0.5+)

- Remote harness spawning (`tenrein spawn`), structured protocol adapters (Codex app-server, ACP, Claude Agent SDK), browser extension for web-based harnesses (FR-GUI-08).
- Verify `agy`, `gemini`, and `dsh` adapters against live upstream releases (PRD Q1–Q3), and migrate `charmbracelet/x/vt` to `charm.land/cvt`.
