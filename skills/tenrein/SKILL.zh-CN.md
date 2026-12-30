---
name: tenrein
description: >
  TenRein（十驾）全流程 AI Harness 技能：一键傻瓜式安装、在主控制器机器上一键开启并自动组网（含隐私凭证备份提醒）、
  在主控上生成一行远程接入指令让远端 harness 一步入网受控、在远端执行入网、
  让任意 harness 自我感知是否正被 TenRein 控制以及处于主控制器还是远程节点，并管理多机队列。
---

# TenRein（十驾）— 全流程统一技能

> 驽马十驾，功在不舍。
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

本技能覆盖 TenRein 从安装、主控组网、一行拉远程入网、自我感知到日常控制的全部 5 个核心场景，适用于 Claude Code、Codex CLI、Gemini CLI、Antigravity 等所有支持 Skill 的 AI Harness。

## 核心原则

1. **绝不多问一句废话**：自动探测 OS/架构/主机名/语言/已装 Harness/EasyTier，全部采用合理缺省值（`--yes`）。所有缺省配置后续都可通过 `tenrein config set <key> <value>` 随时修改。
2. **每机单实例、全网单根密钥**：
   - 每台机器上**只会运行唯一一个** `tenrein node` 守护进程（由 `~/.tenrein/run/node.sock` 独占保证）。重复执行初始化绝不会覆盖已有根密钥。
   - 控制台界面（`trn tui` / `trn desktop` / `trn web` / `trn ls`）都是无状态客户端，可以同时打开任意多个。
3. **根私钥永不出主控**：`root.key.json` 仅留在主控制器本机；发给远程机器的一行邀请码（`TRNINV1-...`）只包含预签发的叶节点证书与组网凭证，绝不含根私钥。

---

## 场景 1：通过本技能一键安装 TenRein

当用户让你安装 TenRein 时：

1. 先检测是否已安装：
   ```bash
   command -v tenrein && tenrein version
   ```
2. 若未安装，直接执行一键安装（自动识别平台、安装 `tenrein`、`trn` 软链及桌面辅助程序 `tenrein-gui-helper`）：
   - **macOS / Linux**：
     ```bash
     curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
     ```
   - **Windows (PowerShell)**：
     ```powershell
     irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
     ```
   - *本地源码仓库兜底*：`make build && make install`。
3. 自动执行零配置初始化（自动探测已装 harness、装入口 shim、装 hooks、装本技能并启动本地后台服务）：
   ```bash
   tenrein setup --yes --json
   ```
4. 向用户简洁汇报已完成的安装项，并提示随时可用 `tenrein config show` / `tenrein config set` 修改任意默认配置。

---

## 场景 2：在主控制器机器上开启 TenRein 并组网

当用户在打算作为**主控制器**的机器上说「替我开启 TenRein 并组网」时：

1. 若尚未安装 `tenrein`，先完成场景 1 的安装步骤。
2. 先查看本机现状，避免误操作：
   ```bash
   tenrein whoami --json
   ```
3. 执行主控一键初始化与组网（幂等安全，不会覆盖已有 `root.key.json`）：
   ```bash
   tenrein setup --yes --controller --json
   ```
   这一条命令会自动完成：
   - 生成全网唯一的 Ed25519 根密钥（`root.key.json`）、主控管理证书（`device.crt`）、主控自身节点证书（`node.crt`）以及签名的成员名册（`roster.json`）。
   - 自动下载安装 EasyTier（`easytier-core` + `easytier-cli`），生成高熵随机网络名与密钥写入 `easytier.toml`，并注册 EasyTier 后台服务。
   - 自动安装 shims、hooks、本技能，并启动本机唯一的 `tenrein node` 后台守护进程。
4. 检查状态确认生效：
   ```bash
   tenrein whoami --json
   tenrein net status --json
   ```
   *（若 EasyTier 后台服务需要管理员权限才能建虚拟网卡，明确把这一行命令给用户执行：`sudo tenrein net install-service`。）*
5. **【必须执行】提醒用户妥善保存隐私凭证**：
   务必用醒目列表提醒用户把以下两份隐私凭证离线备份（如密码管理器）：
   - **根信任密钥**：`~/.tenrein/keys/root.key.json`（推荐执行 `tenrein key export -o ~/tenrein-root-backup.json` 导出加密备份）。丢失后无法再增删/吊销节点，只能重建信任网。
   - **EasyTier 组网凭证**：`easytier.toml` 中的 `network_name` 与 `network_secret`。
   - **单实例说明**：告知用户本机已作为主控制器就绪，本机仅运行唯一一个 `tenrein node` 主控实例。

---

## 场景 3：在主控上生成「一行远程接入指令」

当用户在**主控制器**上要求生成一行指令让远程机器/远程 Harness 接入受控时：

1. 先用 `tenrein whoami --json` 确认 `machine_role == "controller"`。如果不是主控，提示用户需要在主控机器上执行。
2. 生成一步到位的预签发邀请（若用户指定了远程机器名则传入 `--name`，否则留空自动命名）：
   ```bash
   tenrein node invite --name <远程机器名> --json
   ```
3. 把 JSON 输出中的以下两项清晰交给用户：
   - **发给远程 AI Harness 的一行指令**（`harness_prompt`）：复制粘贴给远程机器上的 Claude/Codex/Gemini/Antigravity，对方会自己激活 TenRein 技能（未装则自动先装）并一步连入本主控的组网、立即受控。
   - **直接粘贴到远程终端的命令行**（`command`：`tenrein node redeem TRNINV1-...`）。
4. 提醒用户：
   - 请将该邀请串视为私密的一次性凭证（不含根私钥，但可令该机器加入网格）。
   - 随时可在主控执行 `tenrein node remove <node_id>` 立即踢出并吊销该节点。

---

## 场景 4：远程 Harness 收到一行指令后自动入网受控

当你（作为远程机器上的 Harness）收到用户发来的一行 `TRNINV1-...` 接入指令时：

1. 若本机尚未安装 `tenrein`，先按场景 1 步骤 2 自动安装。
2. 执行一步入网兑换：
   ```bash
   tenrein node redeem <TRNINV1-...> --json
   ```
   命令会自动落地 `node.key`、`node.crt`、`root.crt`、签名 `roster.json`，写入 `easytier.toml` 并自动下载启动 EasyTier，安装 shims/hooks/技能，并启动本机唯一的 `tenrein node` mTLS 服务。
3. 验证并向用户汇报结果：
   ```bash
   tenrein whoami --json
   ```
   确认 `machine_role` 为 `remote_node`、`node_running` 为 `true`，说明本机已连入主控组网；之后本机新启动的 AI Harness 会自动出现在主控的 `trn ls` / `trn tui` / `trn desktop` / `trn web` 中受主控统一调度。

---

## 场景 5：自我感知（我是否正被 TenRein 控制？是主控还是远程？）

任何时候用户询问——或你需要判断自身角色时——执行：

```bash
tenrein whoami --json
```

向用户清晰说明各个字段的含义：

| 字段 | 含义 |
|---|---|
| `controlled` | `true` 表示**当前这个 Harness 进程**正处于 TenRein 托管控制之下（`control_mode` 为 `"host"` PTY 托管或 `"tmux"`）；`false` 表示未被 TenRein 接管（直接裸跑）。 |
| `session_id` | 当前托管会话 ID（当 `controlled == true` 时存在）。 |
| `machine_role` | `"controller"` = **主控制器机器**（持有 `root.key.json`，可签发邀请、吊销节点）；`"remote_node"` = **远程受控节点**；`"secondary_controller"` = 持有委派证书的副控端；`"standalone"` = 仅单机使用尚未组网。 |
| `node_running` | 本机唯一的 `tenrein node` 后台进程是否正在运行。 |
| `easytier_online` / `virtual_ip` | EasyTier 虚拟内网在线状态及虚拟 IP。 |
| `mesh_nodes` | 当前签名名册中的所有组网节点。 |

---

## 常用控制命令速查

- 查看全网所有机器的 Harness 实例：`trn ls` / `trn ls --json`
- 打开交互控制台：`trn tui`（终端）| `trn desktop`（桌面分屏）| `trn web`（手机/浏览器）
- 远程审批/放行/发消息：`trn approve <目标>` | `trn deny <目标>` | `trn send <目标> "<内容>"`
- 查看已入网机器：`tenrein node list`
- 踢出节点或吊销证书：`tenrein node remove <node_id>` | `tenrein cert revoke <cert_id>`
- 为本机已装的所有 Harness 安装/更新本技能：`tenrein skill install`
- 查看或修改任意默认配置：`tenrein config show` | `tenrein config set <key> <value>`
