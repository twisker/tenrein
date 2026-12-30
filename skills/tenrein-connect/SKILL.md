---
name: tenrein-connect
description: Control how a machine connects to, pairs with, or acts as a TenRein main controller. Automates root key initialization and backup, online/offline node pairing (`node join` and `node approve`), restarting nodes into mTLS mode, adding stateless secondary controllers (new laptops/phones), issuing least-privilege certificates, and revoking lost devices.
---

# TenRein Controller Connection & Trust Management Skill

Use this skill whenever the user asks to **connect this machine to a main controller, initialize a controller, pair/approve a node, add a second laptop or phone controller, restrict permissions, revoke a lost device, or remove a node** in TenRein.

> Related skills:
> - **All-in-one unified skill (recommended)**: `skills/tenrein/SKILL.md`
> - Installing TenRein: `skills/install-tenrein/SKILL.md`
> - Setting up EasyTier / LAN networking first: `skills/tenrein-mesh/SKILL.md`

## Core Rules

1. **Detect role automatically**: Run `tenrein whoami --json` (and `tenrein doctor --json`) first to know whether this harness is controlled, whether this machine is `controller` / `remote_node` / `standalone`, and skip completed steps.
2. **Only ask strictly required info**:
   - **Root key passphrase**: ask once if the user wants passphrase encryption (default: interactive prompt or `--no-passphrase` if the user asks for unattended setup).
   - **Pairing code (`TRN1-...`)**: when approving a remote node, ask ONLY for the pairing code printed on that node (unless you also have SSH access to fetch it).
   - **Least-privilege scope**: default to `admin` for the owner's primary controller, and `read,input,approve` (90d TTL) for secondary devices unless specified otherwise.
3. **Never transmit secrets**: Never copy `~/.tenrein/keys/root.key.json` to regular worker nodes, and never copy harness account credentials (`~/.tenrein/profiles/`) across machines.

---

## Workflow 1: Initialize the Main Controller (Trust Root)

1. Verify networking is ready (`tenrein net status --json`; if offline and multi-machine is desired, run `skills/tenrein-mesh/SKILL.md` first).
2. Initialize the Ed25519 root key, initial signed Roster v1, and local admin controller certificate:
   ```sh
   tenrein key init
   ```
   *(If running non-interactively and the user opted for no passphrase, pass `--no-passphrase`.)*
3. Export an offline backup of the root key immediately and tell the user where it was saved:
   ```sh
   tenrein key export -o ~/tenrein-root-backup.json
   ```
4. If this main controller ALSO runs AI harnesses locally, pair it with itself or keep its local Unix socket active (`tenrein node install-service`) — `tenrein tui`, `tenrein desktop`, and `tenrein ls` automatically combine the local node + all remote nodes in the roster!

---

## Workflow 2: Connect a Worker Node to the Main Controller

### Recommended (Zero Round-Trip — One-Line Invite):
1. **On the Main Controller**:
   ```sh
   tenrein node invite --name <REMOTE_NAME> --json
   ```
   Hand the printed `harness_prompt` (or `tenrein node redeem TRNINV1-...` command) to the remote machine or remote AI harness.
2. **On the Remote Machine / Remote Harness**:
   ```sh
   tenrein node redeem "TRNINV1-..." --json
   ```
   This single step installs certs, signed roster, EasyTier config & service, shims/hooks/skills, and restarts `tenrein node` into mTLS mode automatically. Verify with `tenrein whoami --json` (`machine_role: "remote_node"`).

### Alternative (2-Step Interactive Pairing):
#### On the Worker Node:
1. Ensure the node is on the same mesh/LAN as the controller (`tenrein net status --json`). If not, follow `skills/tenrein-mesh/SKILL.md` first.
2. Start pairing:
   ```sh
   tenrein node join
   ```
   *(Uses the inferred hostname by default; pass `--name <custom>` only if the user requested a custom node name.)*
3. Give the user the printed `tenrein node approve TRN1-...` command (or QR code) to run on the main controller.
4. Once approved online, `node join` exits automatically with `✓ Node ... joined successfully!`.
   - **Offline fallback**: If the controller couldn't reach port `7434` directly and printed `TRNACK1-...`, finish pairing on the node with:
     ```sh
     tenrein node join --complete "TRNACK1-..."
     ```
5. **Restart `tenrein node`** so the mTLS listener on port `7433` activates immediately:
   ```sh
   tenrein node install-service
   ```
6. Verify with `tenrein doctor --json` — confirm `pki: ok` (`+ node cert`) and `roster: ok`.

### On the Main Controller:
1. Approve the node's pairing code:
   ```sh
   tenrein node approve "TRN1-..."
   ```
2. Verify the node appears online over mTLS:
   ```sh
   tenrein node list --json
   tenrein ls
   ```

---

## Workflow 3: Connect a Secondary Controller (New Laptop / Travel Device — Scenario S6)

Controllers are stateless — they only need a device certificate and the root CA cert:

1. **On the machine holding the root key**, issue a scoped certificate:
   ```sh
   tenrein cert issue "<DEVICE_NAME>" \
     --scopes "read,input,approve,interrupt" \
     --ttl 90d \
     --out ~/tenrein-transfer-<DEVICE_NAME>/
   ```
   *(Optional: pass `--nodes mac-a,win-b` to restrict which nodes this device may control, or `--scopes read` for a read-only device.)*
2. Instruct the user to copy `device.key`, `device.crt`, and `root.crt` into `~/.tenrein/keys/` on the new laptop (copying `roster.json` into `~/.tenrein/` is optional — connecting to any online node on the mesh automatically syncs the full roster!).
3. Join the new laptop to the same EasyTier mesh (`skills/tenrein-mesh/SKILL.md`), then verify:
   ```sh
   tenrein node list
   tenrein ls
   ```

---

## Workflow 4: Connect a Phone or Desktop Controller

- **Phone browser (QR code, no client-cert install needed)**:
  Run on the controller or any joined node:
  ```sh
  tenrein web
  ```
  Have the user scan the terminal QR code from their phone (connected to the same EasyTier/LAN network).
- **Desktop GUI window**:
  ```sh
  tenrein desktop
  ```

---

## Workflow 5: Revoke a Lost Device or Remove a Retired Node

- **Revoke a lost/compromised controller certificate** (immediately rejected at mTLS handshake across all synced nodes):
  ```sh
  tenrein cert list
  tenrein cert revoke <CERT_ID>
  ```
- **Remove a retired node** (removes from Roster + revokes its node cert + pushes update):
  ```sh
  tenrein node remove <NODE_ID_OR_NAME>
  ```
