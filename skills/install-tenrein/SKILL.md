---
name: install-tenrein
description: One-click, zero-friction installation and setup of TenRein (十驾) by an AI coding harness (Claude Code, Codex, Antigravity, Gemini CLI). Auto-detects the OS, installed harnesses, GUI apps, and third-party dependencies (EasyTier, tenrein-gui-helper), infers sensible defaults without bothering the user with unnecessary questions, configures shims/hooks/services automatically, and verifies the installation with `tenrein doctor`.
---

# Install & Configure TenRein (Zero-Friction Skill)

Use this skill whenever the user asks you to install, set up, or configure **TenRein (`trn`)** on this machine (or join this machine to an existing TenRein multi-machine mesh).

> Full TenRein Skill Suite:
> - **Install & auto-setup** (this skill): `skills/install-tenrein/SKILL.md`
> - **Mesh networking & EasyTier control**: `skills/tenrein-mesh/SKILL.md`
> - **Main controller connection, pairing & trust management**: `skills/tenrein-connect/SKILL.md`

## Core UX Rules (MUST FOLLOW)

1. **Minimize questions**: NEVER ask the user for anything that can be auto-detected or given a sensible default (hostname, language, installed harnesses, PATH, port numbers, scrollback size, stall timeout, EasyTier subnet, EasyTier network name/secret).
2. **Only ask strictly required information**:
   - **Single-machine setup**: **0 questions required** — just install and run `tenrein setup --yes`.
   - **Multi-machine setup**: only ask (a) whether this machine is the **first controller** or a **joining node**, and if joining, (b) the EasyTier `network_name` + `network_secret` (if not already given in the prompt).
   - **Push notifications** (optional, ask only if the user mentioned notifications): only the channel type and URL/key.
3. **Auto-install third-party dependencies**:
   - Install `tenrein-gui-helper` alongside `tenrein` automatically (from release or local `swiftc` / `go build`).
   - For multi-machine mode, install EasyTier automatically via `tenrein net install-easytier` and auto-generate `~/.tenrein/easytier.toml` wired into `~/.tenrein/config.toml`.
4. **Always show how to customize defaults later**: At the end, list the inferred defaults you chose and tell the user they can change any value with `tenrein config set <key> <value>` or `tenrein config edit`.

---

## Step 1: Silently Probe the Environment

Run a single shell check without asking the user:

- On macOS / Linux:
  ```sh
  uname -sm; command -v tenrein go git swiftc easytier-core easytier-cli tmux claude codex gemini agy || true
  ```
- On Windows PowerShell:
  ```powershell
  [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture; foreach ($c in 'tenrein','go','git','dotnet','easytier-core','claude','codex','gemini','agy') { if (Get-Command $c -ErrorAction SilentlyContinue) { $c } }
  ```

If `tenrein` is already installed, run `tenrein setup --detect --json` to see the exact auto-detected state.

---

## Step 2: Install `tenrein`, `trn`, and `tenrein-gui-helper`

If `tenrein` is not yet installed (or user requested upgrade):

- **macOS / Linux**:
  ```sh
  curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh -s -- --no-setup
  ```
  *(The script automatically downloads the prebuilt release + `tenrein-gui-helper`, or transparently falls back to building from source with Go + `swiftc` if Go is installed and no release asset exists yet.)*

- **Windows (PowerShell)**:
  ```powershell
  $env:TENREIN_NO_SETUP="1"; irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
  ```
  If `dotnet` is installed and `tenrein-gui-helper.exe` was not downloaded, optionally build it from the repo:
  `dotnet publish helpers/windows/tenrein-gui-helper.csproj -c Release -r win-x64 -o "$env:LOCALAPPDATA\tenrein\bin"`

Ensure `~/.local/bin` (Unix) or `$env:LOCALAPPDATA\tenrein\bin` (Windows) is on `PATH` in the current command session.

---

## Step 3: Run Automatic Setup (`tenrein setup --yes`)

Pick the exact command matching the user's goal:

### Case A: Single-machine setup (default when user just says "install TenRein")

```sh
tenrein setup --yes --json
```

This automatically:
- Infers `node.name` (hostname) and `ui.lang` (system locale) and writes `~/.tenrein/config.toml`;
- Installs entry-point shims for every detected CLI harness (`claude`, `codex`, `gemini`, `agy`);
- Backs up configs and installs hooks for every detected hook-capable harness (`claude`, `codex`, `gemini`);
- Registers and starts the login daemon (`launchd` / `systemd --user` / Windows logon Task).

### Case B: Multi-machine — First Controller

```sh
tenrein setup --yes --controller --json
```

This does everything in Case A **plus**:
- Downloads & installs EasyTier (`easytier-core` & `easytier-cli`) into `~/.tenrein/tools/` automatically;
- Generates a random EasyTier network name + secret, writes `~/.tenrein/easytier.toml`, and syncs them into `config.toml`;
- Initializes the Ed25519 root key, initial signed Roster v1, and a local `admin` controller certificate.

Then remind the user to:
1. Back up the root key (`tenrein key export -o ~/tenrein-root-backup.json`);
2. Start EasyTier (`sudo ~/.tenrein/tools/easytier-core -c ~/.tenrein/easytier.toml`);
3. Run the printed one-line `tenrein setup --yes --mesh --net-name ... --net-secret ...` command on their other machines.

### Case C: Multi-machine — Joining an Existing Mesh

Ask ONLY for `net-name` and `net-secret` if not provided, then run:

```sh
tenrein setup --yes --mesh --net-name "<NET_NAME>" --net-secret "<NET_SECRET>" --json
```

Then start EasyTier and run `tenrein node join` so the user gets the QR/pairing code to approve on their controller (`tenrein node approve TRN1-...`).

---

## Step 4: Verify & Report Concisely

Run:

```sh
tenrein doctor --json
```

Inspect the JSON output and give the user a clear, concise report:
1. **What was installed & auto-configured** (shims, hooks, background service, GUI helper, EasyTier if enabled);
2. **Any OS permission action only a human can click** (e.g., on macOS, if `gui helper` reports `ax=false` or `screen=false`, give the exact System Settings path; remind them to open a new terminal so `PATH` picks up the shims);
3. **How to start right now**: `trn tui` (terminal), `trn desktop` (desktop window), or `trn web` (scan QR from phone);
4. **How to adjust any inferred default later**:
   ```sh
   tenrein config show
   tenrein config set node.name <new-name>
   tenrein config set host.detach_on_hup true
   tenrein notify add bark --name iphone --url "https://api.day.app/<KEY>"
   ```
