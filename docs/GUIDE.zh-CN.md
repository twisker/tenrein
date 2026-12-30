# TenRein（十驾）使用指南与教程（v0.5）

> **驽马十驾，功在不舍。** ——《荀子·劝学》
>
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

本文档介绍如何一键安装、配置、组网和日常使用 TenRein（命令行短别名 `trn`），完整覆盖 **v0.5（M1–M6 全部里程碑：零配置安装、多机去中心化组网、运维换号交接、GUI 交互与托盘/小组件、远程启动、结构化协议与浏览器扩展）**。

---

## 目录

1. [安装与构建](#1-安装与构建)
2. [单机 5 分钟快速上手](#2-单机-5-分钟快速上手)
3. [多机去中心化组网教程（EasyTier + mTLS）](#3-多机去中心化组网教程easytier--mtls)
4. [安全模型：根密钥、证书权限与吊销](#4-安全模型根密钥证书权限与吊销)
5. [换一台电脑 / 新增控制端（无状态迁移）](#5-换一台电脑--新增控制端无状态迁移)
6. [核心概念与状态机](#6-核心概念与状态机)
7. [入口替换（Shim）详解](#7-入口替换shim详解)
8. [Hooks 集成](#8-hooks-集成)
9. [TUI 控制台操作指南](#9-tui-控制台操作指南)
10. [运维能力：换号重启、跨 Harness 交接与批量操作（v0.2）](#10-运维能力换号重启跨-harness-交接与批量操作v02)
11. [DeepSeek Harness、tmux 兼容与脱离终端运行（v0.2）](#11-deepseek-harnesstmux-兼容与脱离终端运行v02)
12. [GUI Harness 交互接入、桌面控制端与硬件红绿灯（v0.4）](#12-gui-harness-交互接入桌面控制端与硬件红绿灯v04)
13. [命令行完整参考（CLI）](#13-命令行完整参考cli)
14. [通知推送配置](#14-通知推送配置)
15. [配置文件参考（config.toml）](#15-配置文件参考configtoml)
16. [自定义规则包（Adapter Rule Pack）](#16-自定义规则包adapter-rule-pack)
17. [开机自启、排障与彻底卸载](#17-开机自启排障与彻底卸载)

---

## 1. 一键傻瓜式安装与 Harness 自安装

### 方式 A：一行脚本全自动安装（推荐，零输入）

脚本会自动下载 `tenrein`、`trn` 与平台原生 `tenrein-gui-helper`（若尚无预编译 Release 且本机有 Go，自动从源码编译），并自动运行 `tenrein setup --yes`——**自动探测主机名、系统语言、已安装的 CLI harness 与 hooks，一次性完成配置、shim、hooks 与开机自启服务，无需手工输入任何参数**。

**macOS / Linux：**

```sh
curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
# 多机主控模式（顺带一键下载安装 EasyTier 并初始化根密钥）：
curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh -s -- --controller
```

**Windows（PowerShell）：**

```powershell
irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
# 多机主控模式：
$env:TENREIN_CONTROLLER="1"; irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
```

### 方式 B：让你的 AI Harness 全流程自主管理（内置 Agent Skills）

仓库内置一套中英双语标准 Agent Skills，兼容 Claude Code、Codex、Antigravity（`agy`）、Gemini CLI 等，且统一技能已直接内嵌在 `tenrein` 二进制中（`tenrein setup --yes` 会自动安装到本机检测到的所有 Harness，也可随时执行 `tenrein skill install`）：

| Skill | 适用场景 | 文档 |
|---|---|---|
| ⭐ `tenrein`（统一技能，推荐） | **完整 5 步闭环**：一键安装 → 主控开启并组网（含凭证备份提醒）→ 生成一行远程接入指令 → 远端 harness 一步入网受控 → `whoami` 自我感知（受控状态 + 主控/远程角色）| [EN](../skills/tenrein/SKILL.md) / [中文](../skills/tenrein/SKILL.zh-CN.md) |
| `install-tenrein` | 独立：一键傻瓜式安装与单机初始化 | [EN](../skills/install-tenrein/SKILL.md) / [中文](../skills/install-tenrein/SKILL.zh-CN.md) |
| `tenrein-mesh` | 独立：去中心化组网控制（EasyTier 后台服务、中继、局域网、`NODE_OFFLINE` 排障）| [EN](../skills/tenrein-mesh/SKILL.md) / [中文](../skills/tenrein-mesh/SKILL.zh-CN.md) |
| `tenrein-connect` | 独立：主控制器连接、一行邀请/两步配对、最小权限证书与吊销 | [EN](../skills/tenrein-connect/SKILL.md) / [中文](../skills/tenrein-connect/SKILL.zh-CN.md) |

#### 典型 5 步 AI Harness 协同工作流

1. **用技能安装**：让你的 Harness 加载 `skills/tenrein/SKILL.zh-CN.md` 安装 TenRein。
2. **主控开启并组网**：在主控电脑上对 Harness 说「替我开启 TenRein 并组网」→ 自动执行 `tenrein setup --yes --controller`，初始化本机唯一的 `tenrein node` 守护进程、根密钥与 EasyTier 虚拟内网，并提醒备份 `root.key.json` 与 EasyTier 密钥。
3. **一行指令拉远程入网**：在主控上对 Harness 说「生成一行指令让远程机器加入」→ 执行 `tenrein node invite --name <远程名>`，输出一行可直接粘贴给远端 Harness 的提示词与 `tenrein node redeem TRNINV1-...` 命令（根私钥永不离开主控）。
4. **远端一步入网受控**：把这行指令发给远端机器的 Harness → 自动安装（若未装）并执行 `tenrein node redeem TRNINV1-...`，自动配好 EasyTier、证书、名册与 shim/hooks，立即出现在主控的 `trn ls` / `trn tui` / `trn desktop` / `trn web` 中。
5. **自我感知与单实例保证**：任意 Harness 执行 `tenrein whoami --json` 即可得知自己是否处于 TenRein 托管下（`controlled: true/false`, `control_mode: host|tmux|none`）以及所在机器的角色（`controller` / `remote_node` / `secondary_controller` / `standalone`）。每台机器仅允许运行唯一一个 `tenrein node` 实例（由 `node.sock` 独占锁与幂等 `root.key.json` 保护），但可以同时打开任意多个无状态控制界面。

### 方式 C：从源码构建 + 一键初始化

需要 Go 1.26+（纯 Go，无需 cgo）：

```sh
git clone https://github.com/twisker/tenrein.git
cd tenrein
make build && make helper
./bin/tenrein setup --yes     # 自动探测并完成所有初始化
```

### 后续随时调整任何缺省值

`setup` 推断的所有缺省值都保存在 `config.toml` 中，随时可一键查看或修改：

```sh
trn config show
trn config set node.name office-mac
trn config set host.detach_on_hup true
trn config edit
```

---

## 2. 单机 5 分钟快速上手

如果你只在一台机器上使用，无需任何密钥或组网配置：

### 第一步：启动节点守护进程

```sh
tenrein node run               # 前台试跑
# 或注册登录自启服务（推荐，后台常驻且崩溃自动拉起）：
tenrein node install-service
```

- **macOS**：`~/Library/LaunchAgents/dev.tenrein.node.plist`
- **Linux**：`~/.config/systemd/user/tenrein-node.service`
- **Windows**：当前用户登录计划任务 `TenRein Node`（不装 Windows Service，以免处于 Session 0 看不到用户终端）

### 第二步：安装入口替换（Shim）

```sh
tenrein shim install claude codex
```

重开一个终端窗口（或 `source ~/.zshrc` / `~/.bashrc`），验证：

```sh
tenrein shim doctor
```

### 第三步（推荐）：安装 Hooks

```sh
tenrein hook install claude
tenrein hook install codex
tenrein hook install gemini
```

> 修改原配置前会自动备份到 `~/.tenrein/backups/`，可用 `tenrein hook uninstall <harness>` 一键还原。

### 第四步：照常启动并操控

照常在任意项目目录下运行 `claude` 或 `codex`，然后在另一个终端打开控制台：

```sh
trn tui                                   # 交互式控制台
trn ls                                    # 列表（需要你处理的排最前）
trn show claude@my-project                # 查看详情和实时屏幕
trn approve claude@my-project             # 批准待确认权限
trn send claude@my-project "先跑一下单测"   # 发送指令
trn attach claude@my-project              # 实时接入终端，按 Ctrl-] 退出
```

---

## 3. 多机去中心化组网教程（EasyTier + mTLS）

TenRein **不需要中心服务器**：每台机器运行自己的 `tenrein node`，彼此通过 **EasyTier** 虚拟内网 P2P 互联（打洞失败时自动走公共或自建中继），所有控制流量强制使用 **TLS 1.3 双向认证（mTLS）**，且控制端口 `7433/tcp` **只监听 EasyTier 虚拟网卡和 localhost，绝不暴露公网网卡**。

假设你有：
- **主控电脑（Laptop）**：持有离线根密钥，用于日常打开 `trn tui`；
- **节点 A（macOS）**、**节点 B（Windows）**、**节点 C（Linux 云服务器）**：跑 AI harness 的机器。

### 快捷方式：一行指令零往返组网（推荐）

如果不希望手工逐台配 EasyTier 再来回拷贝配对码，直接用以下 3 条命令即可完成全流程：

```sh
# 1. 在主控制器机器上一次性初始化根密钥 + EasyTier + 后台服务（幂等安全）
tenrein setup --yes --controller
tenrein key export -o ~/tenrein-root-backup.json    # 备份根密钥！

# 2. 在主控制器上为远端机器生成「一行接入指令」（不含根私钥）
tenrein node invite --name worker-1

# 3. 把输出的一行命令（或提示词）粘贴到远端机器 / 远端 Harness：
tenrein node redeem TRNINV1-...
```

完成后，在任意机器执行 `tenrein whoami` 即可查看自身角色（`controller` / `remote_node`）与是否被 TenRein 控制。

---

### 手动分步方式（进阶 / 精细控制）

### 步骤 1：配置 EasyTier 虚拟内网

在主控电脑上生成一组虚拟网络配置：

```sh
tenrein net init
```

输出会生成 `~/.tenrein/easytier.toml` 以及其他机器的加入命令，例如：

```sh
tenrein net init --name "tenrein-a1b2c3d4" --secret "<32位随机密钥>"
```

在所有节点和主控电脑上安装并启动 `easytier-core -c ~/.tenrein/easytier.toml`（详见 `net init` 打印的平台启动指引），然后检查连通性：

```sh
tenrein net status
```

能看到本机虚拟 IP（如 `10.144.144.2`）以及各 peer 的连接方式（`p2p` / `relay`）和延迟，即表示虚拟内网就绪。

> 如果在纯局域网或自定义组网环境下使用，也可在 `config.toml` 中设置 `[network] provider = "manual"` 并指定 `listen_addrs`。

### 步骤 2：在主控电脑初始化根密钥（信任根）

```sh
tenrein key init
```

它会交互式提示输入保护口令，并完成三件事：
1. 生成 Ed25519 根密钥，使用 scrypt + AES-256-GCM 加密保存到 `~/.tenrein/keys/root.key.json`；
2. 生成初始签名名册 `~/.tenrein/roster.json`（v1）；
3. 为本机签发一张 `admin` 控制端设备证书（`device.key` / `device.crt`）。

强烈建议立即导出根密钥离线备份：

```sh
tenrein key export -o ~/tenrein-root-backup.json
```

### 步骤 3：将各台机器加入名册（配对）

在 **节点 A** 上执行：

```sh
tenrein node join --name mac-a
```

终端会同时显示一个 **二维码** 和一条 **一次性配对码**（`TRN1-...`），并等待主控批准。

在 **主控电脑** 上复制执行提示的批准命令：

```sh
tenrein node approve TRN1-...
```

主控解锁根密钥后会：
- 为节点 A 签发节点证书（`node.crt`）；
- 把节点 A 写入名册、递增版本号并重新签名；
- 自动把证书和最新名册下发给等待中的 `node join` 进程，并同步给集群中已有的其他节点。

> **离线配对兜底**：如果执行 `approve` 时暂时连不上节点 A（或加上 `--offline`），`approve` 会输出一段 `TRNACK1-...` 响应码，在节点 A 执行 `tenrein node join --complete TRNACK1-...` 即可完成入网。

### 步骤 4：启动各节点并统一控制

在节点 A / B / C 上启动（或重启）守护进程：

```sh
tenrein node install-service   # 或 tenrein node run
```

回到主控电脑验证：

```sh
tenrein node list              # 查看所有节点在线状态（ONLINE / NODE_OFFLINE）
tenrein ls                     # 一屏聚合所有节点的全部 harness 实例
tenrein tui                    # 多节点实时 TUI 控制台
```

之后无论用 `trn approve node-b/codex@proj-x`、`trn send` 还是 `trn attach`，都会自动通过 mTLS 路由到目标节点；即使控制端关机，各节点仍照常工作并直接推送通知。

---

## 4. 安全模型：根密钥、证书权限与吊销

### 最小权限签发设备证书

可以按设备用途签发不同权限范围（scopes）和节点限制的证书：

可用 scopes：`read`、`input`、`approve`、`interrupt`、`account`、`handoff`、`spawn`、`admin`。

```sh
# 签发一张只能查看和批准、且只能访问 mac-a 与 win-b、有效期 90 天的证书
tenrein cert issue ipad-mini \
  --scopes read,approve \
  --nodes mac-a,win-b \
  --ttl 90d \
  --out ~/transfer/ipad-mini/
```

查看已签发的所有证书：

```sh
tenrein cert list
```

### 立即吊销丢失设备的证书

如果某台控制端设备丢失：

```sh
tenrein cert revoke <cert-id>
```

该命令会把证书 ID 写入名册的吊销名单、递增版本号并用根密钥签名，然后立即推送到所有在线节点（节点之间也会自动 gossip 同步）。**被吊销的证书在 mTLS 握手阶段会被立即拒绝**；名册版本号单调递增，节点会拒绝任何低版本的回滚攻击。

### 移除退役节点

```sh
tenrein node remove <node-id-or-name>
```

会从名册删除该节点、同时吊销其节点证书并推送全网。

---

## 5. 换一台电脑 / 新增控制端（无状态迁移）

控制端不存业务状态。出差换一台新笔记本（场景 S6）只需：

1. 在持有根密钥的设备上签发新证书（或在新机器 `tenrein key import` 根密钥备份后用 `tenrein cert issue --install`）：
   ```sh
   tenrein cert issue travel-laptop --scopes read,input,approve,interrupt --out /tmp/travel/
   ```
2. 将生成的 `device.key`、`device.crt`、`root.crt` 复制到新电脑的 `~/.tenrein/keys/`（若有 `roster.json` 也可一并放到 `~/.tenrein/`；**不复制也能自动从任意一个在线节点拉取完整名册**）。
3. 让新电脑加入同一个 EasyTier 网络（`tenrein net init --name ... --secret ...`）。
4. 运行 `trn node list` 或 `trn tui`——新电脑会自动连上所有节点，全部实例状态完整呈现。

---

## 6. 核心概念与状态机

### 状态与红绿灯

| 状态 | 标识 | 含义 | 默认推送通知 |
|---|---|---|---|
| `WAITING_APPROVAL` | 🟡 | 等待权限批准（执行命令、修改文件等）| 是 |
| `WAITING_INPUT` | 🟡 | 等待人工回答或确认方案 | 是 |
| `BLOCKED_QUOTA` | 🔴（闪烁）| 额度耗尽或触发限流 | 是 |
| `ERROR` | 🔴 | 发生错误 | 是 |
| `STALLED` | 🟠 | 运行中超过 `stall_minutes` 无任何输出或事件（恢复输出后自动回到 `RUNNING`）| 可选 |
| `RUNNING` | 🟢 | 正在工作 | 否 |
| `IDLE_DONE` | 🔵 | 本轮完成，等待新任务 | 可选 |
| `STOPPED` | ⚫ | 进程已退出（非零退出码默认推送）| 仅异常时 |
| `UNKNOWN` | ⚪ | 信号不足 | 否 |
| `NODE_OFFLINE` | ⚪（虚线）| 所在节点离线，恢复在线后自动重连 | — |

### 信号融合优先级

`hook`（最高） > `api` > `log` > `screen`（800ms 去抖） > `timer`（卡住检测） > `process`

高优先级信号生效后有 2 秒保护窗口，防止滞后的屏幕帧误覆盖；窗口内到来的低优先级变化会暂存并在窗口结束后自动生效。

### 接入等级（`LVL` 列）

- **A（本地 API）**：通过本地 HTTP API 接入的 Web 形态 harness（如 DeepSeek Harness），支持状态同步、查看消息、审批与发消息。
- **B（Host 托管 / tmux 兼容）**：经由入口替换启动，或自动发现的已有 tmux pane。支持查看屏幕、批准/拒绝、发消息、中断；Host 会话还支持实时接入终端和原地换号重启。
- **C（仅 Hooks / 只读）**：未走入口替换但触发了 hooks 的实例，仅支持查看状态与摘要。
- **D（GUI 无障碍 / 交互）**：桌面端 GUI 应用（Antigravity、Claude 桌面版、ChatGPT 桌面版、Codex 桌面版等），通过原生 `tenrein-gui-helper` 识别状态、提供按需窗口截图，并支持远程点击批准/拒绝按钮与输入消息（可通过 `[gui] interactive = false` 设为严格只读）。

---

## 7. 入口替换（Shim）详解

```sh
tenrein shim install claude codex agy gemini   # 安装入口替换并前置 PATH
tenrein shim list                              # 查看已安装列表
tenrein shim doctor                            # 诊断 PATH 顺序、递归检测与二进制哈希校验
tenrein shim uninstall codex                   # 卸载单个
tenrein shim uninstall                         # 卸载全部并自动还原 PATH
```

- **临时绕过**：`TENREIN_DISABLE=1 claude` 直接运行真实程序。
- **非交互放行**：管道或脚本调用（如 `claude -p "..."`）不创建 PTY，保持精确的 stdin/stdout 语义。
- **出错不碍事**：任何 PTY 或 IPC 异常都自动退回直接运行真实程序，仅在 `~/.tenrein/logs/host.log` 记录警告。
- **Windows**：自动检测真实程序是否位于系统 PATH，如是则在 PowerShell Profile 写入兜底函数并给出 CMD 指引。

---

## 8. Hooks 集成

| Harness | 配置文件 | 安装 | 卸载 |
|---|---|---|---|
| Claude Code | `$CLAUDE_CONFIG_DIR/settings.json`（默认 `~/.claude/settings.json`）| `tenrein hook install claude` | `tenrein hook uninstall claude` |
| Codex CLI | `$CODEX_HOME/config.toml`（默认 `~/.codex/config.toml`）| `tenrein hook install codex` | `tenrein hook uninstall codex` |
| Gemini CLI | `~/.gemini/settings.json` | `tenrein hook install gemini` | `tenrein hook uninstall gemini` |

---

## 9. TUI 控制台操作指南

运行 `trn tui`（可指定 `--lang zh` 或 `--lang en`）。启动时并行连接所有节点，先连上的节点 2 秒内立即展示，离线节点显示为 `◌ <节点名> NODE_OFFLINE` 并自动重连。

| 按键 | 功能 | 说明 |
|---|---|---|
| `↑` / `k`、`↓` / `j` | 切换选中实例 | — |
| `Space` | 多选标记（`✓`）| 配合 `A` 对多个实例批量批准 |
| `a` / `d` | 批准 / 拒绝 | 携带状态版本号防止并发重复审批 |
| `A`（Shift+A）| 批量批准 | 批量批准已勾选的实例；若未勾选，则批量批准所有 `WAITING_APPROVAL` 实例 |
| `i` | 输入消息 | 底部弹出输入框，`Enter` 发送，`Esc` 取消 |
| `c` | 继续 | 发送规则包定义的“继续”指令 |
| `x` | 中断 | 需按 `y` 二次确认 |
| `t` / `Enter` | 实时接入终端 | 支持跨机器 mTLS 实时终端；按 **`Ctrl-]`** 退出接入 |
| `s` | 原地换号重启 | 输入目标 profile 名（留空采用推荐可用账号），按 `y` 确认后原地重启并继续 |
| `h` | 跨 Harness 交接 | 输入目标 harness（如 `codex` / `claude`），按 `y` 确认后生成交接包并拉起新会话 |
| `/` | 过滤 | 按节点/项目/harness/状态/ID 实时过滤 |
| `v` | 切换视图 | 全部（按节点）→ 只看需要我的 → 按项目 → 按 harness |
| `?` | 帮助 | 底部显示快捷键提示 |
| `q` / `Ctrl-C` | 退出 TUI | 不影响任何运行中的 harness |

---

## 10. 运维能力：换号重启、跨 Harness 交接与批量操作（v0.2）

### 账号 Profile 管理与原地换号重启（场景 S3）

每个节点本地维护各自的账号 profile（对应独立配置目录，如 Claude Code 的 `CLAUDE_CONFIG_DIR`、Codex 的 `CODEX_HOME`）。**账号凭据只保存在本机目录中，永不经过网络传输。**

```sh
# 1. 在目标机器本机添加账号 profile 并完成登录
tenrein account add claude --name work
tenrein account add claude --name personal

# 2. 查看节点上的账号列表与额度可用状态（推荐可用账号排最前）
tenrein account list claude [--node mac-a]

# 3. 当某个实例显示 BLOCKED_QUOTA 时，原地换号重启并自动继续（终端窗口不关闭）
trn switch mac-a/claude@proj-x personal
# 或不指定 profile 名，由节点自动推荐可用的备选账号：
trn switch mac-a/claude@proj-x

# 4. 移除 profile（加 --purge 同时删除本地凭据目录）
tenrein account remove claude personal [--purge]
```

> 合规提示：TenRein 仅提供**人工确认的**账号切换，不提供无人值守的自动轮换。请确保使用方式符合各 AI 工具与模型提供商的服务条款。

### 跨 Harness 交接：换一个工具接着干（场景 S4）

当某个 harness 的所有账号都没有额度，或者希望换一个模型/工具接手当前工作目录时：

```sh
# 预览生成的交接包 task.md
trn handoff mac-a/claude@proj-x --to codex --preview

# 编辑 task.md 后确认交接，在同一节点的同一目录下拉起 Codex 后台会话并注入交接提示
trn handoff mac-a/claude@proj-x --to codex --edit [--account work]
```

交接包保存在节点的 `~/.tenrein/handoffs/<new-session-id>/` 下，包含：
- `task.md`：从最近会话日志（JSONL transcript）和终端滚动缓冲提取的目标、进展与上下文；
- `git.txt`：当前分支、`git status --short` 与 `git diff --stat`；
- `context.json`：来源节点、目录、harness、账号与时间元数据。

新拉起的后台会话可随时通过 `trn attach <new-id>` 或在 TUI 按 `t` 实时接入。

### 批量操作

```sh
# 批量批准所有等待审批的实例（或指定多个 ID / 节点）
trn batch approve --all-waiting [--node mac-a]
trn batch approve id1 id2 id3

# 批量拒绝
trn batch deny --all-waiting

# 向多个空闲实例批量发送同一条指令
trn batch send --text "请运行全部单测并汇总结果" --all-idle
```

---

## 11. DeepSeek Harness、tmux 兼容与脱离终端运行（v0.2）

### DeepSeek Harness（`dsh`）本地 API 适配器

`tenrein node` 默认每 5 秒轻量探测本机 `127.0.0.1:3080`（可在 `config.toml` 的 `[node] dsh_addr` 修改，设为 `"off"` 关闭）。当本机启动了 `npx @deepseek-ai/dsh` 时，节点会自动发现其活跃会话并以 **接入等级 A** 呈现在 TUI 和 `trn ls` 中，支持查看消息、审批与发送消息。

### 已有 tmux 会话兼容适配器

只要本机装有 `tmux` 且 `[node] tmux = true`（默认开启），节点会自动发现**未走 TenRein shim**、直接在 tmux pane 中运行的已知 harness（`claude`、`codex`、`gemini`、`agy` 等），通过 `capture-pane` 识别状态并通过 `send-keys` 支持远程审批、发消息与中断。

### 脱离终端继续运行

- 在 `config.toml` 中设置 `[host] detach_on_hup = true` 后，即使不小心关掉本地终端窗口（触发 `SIGHUP`），托管进程也会在后台继续运行，之后随时可用 `trn attach <id>` 重新接入。
- 也可以直接后台无头启动托管会话：`tenrein host --headless --dir /path/to/proj -- claude`。

---

## 12. GUI Harness 交互接入、桌面控制端与硬件红绿灯（v0.4）

### 桌面端 GUI Harness 交互接入（场景 S7）

TenRein 通过三平台原生 `tenrein-gui-helper`（macOS Swift AX / Windows C# UIA / Linux AT-SPI2）支持桌面端 AI 工具的**状态识别、按需窗口截图以及远程交互操作**（批准/拒绝点击、输入消息、中断）：
- 优先通过无障碍树精确定位规则包声明的按钮或输入框（如 `Allow`、`Accept`、`Approve`、`允许`）；
- 当规则包配置了 `click_rel: [0.85, 0.90]` 且无障碍按钮未命中时，自动退回到窗口相对坐标点击；
- 若仅需只读监控，可执行 `tenrein config set gui.interactive false`。

**构建辅助进程（使用 `install.sh`/`install.ps1` 时会自动尝试一并安装）：**
- **macOS / Linux**：`make helper`（生成 `bin/tenrein-gui-helper`）
- **Windows**：`dotnet publish helpers/windows/tenrein-gui-helper.csproj -c Release -r win-x64 -o bin/`

**系统权限说明（可用 `trn doctor` 一键检查）：**
- **macOS**：在「系统设置 → 隐私与安全性」中开启 **辅助功能** 与 **录屏与系统录音** 权限。
- **Windows**：受 UIPI 限制，非管理员进程无法操作管理员窗口。
- **Linux**：Wayland 限制跨窗口截图与模拟输入，X11 下安装 `python3-pyatspi`、`wmctrl`、`xdotool` 与 ImageMagick `import` 效果最佳。

**查看 GUI 窗口截图（按需单帧，不推送连续画面）：**
```sh
trn show <gui-id> --save-screenshot window.png
```

> **可选视觉模型兜底（默认关闭）**：当无障碍树无法识别状态时，可在 `[gui]` 段配置 `vision_enable = true` 及 OpenAI 兼容接口，按窗口频率限流（默认 ≥ 60 秒/次）分类。

### 桌面 GUI 控制端、最小化到托盘与手机桌面小组件

界面采用**克制的轻拟物工匠设计体系**（铂金浅灰/暗夜钛灰双色系、温润微渐变瓷质浮窗、内凹分段槽与微凸物理按键、优雅无衬线排版、以及带凹槽灯座与玻璃反光的**立体圆形红绿灯**），同一套零外部依赖的内嵌界面自适应桌面双栏与手机单栏卡片流：

1. **桌面独立窗口与系统托盘（`tenrein desktop`）**：
   ```sh
   trn desktop              # 启动桌面窗口 + 系统托盘（支持一键「最小化到托盘」）
   trn desktop --tray-only  # 启动时直接最小化驻留系统托盘，不弹窗
   ```
   - 在 `127.0.0.1` 随机端口启动多节点聚合服务（带 256 位随机令牌），以独立 App 窗口打开；
   - **最小化到系统托盘**（macOS 原生菜单栏 `tenrein-tray`，执行 `make helper` 或 `make tray` 编译；Windows 内置原生 `NotifyIcon` 无需额外依赖）：点击顶栏「最小化到托盘」或直接关闭窗口后，进程继续驻留系统托盘，菜单里**只显示每个 Harness 的「红绿灯 + Harness 名称」**，点击任意一项即刻弹出窗口并直达该 Harness 的控制面板。
2. **手机网页控制与桌面红绿灯小组件（`tenrein web`）**：
   ```sh
   trn web [--port 7435]
   ```
   - 仅监听 EasyTier 虚拟网卡与 localhost，在终端同时输出控制台链接与极简小组件链接，手机同网扫码即用。
   - **手机桌面纯红绿灯小组件（只显示立体红绿灯，不占文字空间；点击任意一盏灯直达该 Harness 控制界面）**：
     - **纯红绿灯条 PWA（`/widget`）**：凹槽灯座里只排列发光立体红绿灯珠，支持 iOS/Android 浏览器「添加到主屏幕」，点任意一盏灯直达 `/ui#inst=<id>`；
     - **iOS 主屏原生小组件（Scriptable）**：在手机网页顶栏点击「手机小组件」→ 一键复制 `/widget/scriptable.js`，粘贴进免费 App **Scriptable** 即可在 iPhone 桌面放置纯立体红绿灯小组件，点击任意单个灯直达对应 Harness；
     - **Android 桌面小组件（KWGT / HTTP Widget）**：直接订阅 `GET /api/widget` 轻量 JSON（每条已包含 `light` 与直达深链 `url`）。
3. **节点 mTLS 直出 `/ui` 与 `/widget`**：持有客户端证书的设备可直接访问 `https://<node-easytier-ip>:7433/ui` 或 `/widget`。

### 硬件红绿灯接口（ESP32 / Home Assistant / MQTT / WebSocket）

节点内置面向物理红绿灯或桌面状态灯的实时事件推送：
- **HTTP JSON / WebSocket**：
  - 节点 mTLS 接口自带 `GET /v1/lights` 与 `GET /v1/lights/ws`；
  - 若需给局域网内的 ESP32 免证书订阅，可配置监听内网地址：
    ```sh
    trn config set lights.listen 192.168.1.10:7436
    ```
    推送载荷示例：`{"node":"mac-a","status":"WAITING_APPROVAL","light":"yellow","blink":false,"needs_me":1,"total":3}`（额度耗尽时 `light:"red","blink":true`）。
- **MQTT 3.1.1（零外部依赖，Retained 推送）**：
  ```sh
  trn config set lights.mqtt_broker 192.168.1.5:1883
  trn config set lights.mqtt_topic tenrein/lights
  ```
  配置后重启节点即可直接推送至 Mosquitto / Home Assistant / ESP32。

---

## 13. 命令行完整参考（CLI）

所有命令支持 `--json`。实例 `<id>` 支持跨节点模糊匹配（如 `node-b/codex@proj-x`、`codex@proj-x` 或 ID 前缀）。

```sh
# 自我感知、一键初始化、技能与配置管理
trn whoami                     # 查看本 harness 是否受控、本机是主控还是远程节点
trn setup [--yes] [--detect] [--mesh] [--controller] [--no-skill] [--no-easytier]
trn skill install [--dir <d>]  # 安装内置统一 AI Harness Skill
trn config show | set <key> <value> | edit
trn net install-easytier [--version latest]
trn net install-service | uninstall-service
trn net join-cmd

# 密钥与证书
trn key init [--no-passphrase] [--passphrase <p>] [--force]
trn key export [-o backup.json]
trn key import <backup.json> [--force]
trn cert issue <device> --scopes read,approve [--nodes A,B] [--ttl 90d] [--out dir] [--install]
trn cert list
trn cert revoke <cert-id>

# 虚拟内网
trn net init [--name <net>] [--secret <sec>] [--peer <uri>...] [--ipv4 <ip>]
trn net status

# 节点管理
trn node run [-v]
trn node install-service | uninstall-service
trn node invite [--name <n>] [--ttl 5y] [--addr <ip:port>]
trn node redeem <TRNINV1-...> [--name <n>] [--port <p>]
trn node join [--name <n>] [--port 7434] [--complete <TRNACK1-...>]
trn node approve <TRN1-...> [--addr <ip:port>] [--offline]
trn node list
trn node remove <id|name>

# 实例查看与操控（自动跨节点路由）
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

# 账号换号、跨 Harness 交接、远程启动与浏览器扩展
trn account add <harness> --name <profile> [--env VAR] [--no-login]
trn account list [harness] [--node <name>]
trn account remove <harness> <name> [--purge]
trn switch <id> [profile] [-y]
trn handoff <id> --to <target-harness> [--account <profile>] [--edit] [--preview] [-y]
trn launch <harness> [--node <name>] [--dir <path>] [--protocol pty|acp|claude-json|codex-json] [--prompt <msg>] [-y]
trn browser token              # 获取/生成浏览器扩展本机桥接令牌
trn batch approve|deny [--all-waiting] [--node <name>] [id...]
trn batch send --text <msg> [--all-idle] [--node <name>] [id...]

# 入口替换、Hooks、规则包、通知与运维
trn shim install <harness...> | uninstall [harness...] | list | doctor
trn hook install <harness> | uninstall <harness>
trn adapter list | test <pack> <file|-> | reload
trn notify add <bark|ntfy|feishu|wecom|telegram|webhook> ... | list | remove <name> | test
trn tui [--lang zh|en]
trn desktop [--no-open]
trn web [--port 7435] [--token <t>] [--no-qr]
trn doctor
trn logs [-f] [--which node|host]
trn uninstall [--purge]
trn version
```

**退出码**：`0` 成功 · `1` 一般错误 · `2` 节点未运行/不可达 · `3` 待审批项已被他人处理（`already handled`）。

---

## 14. 通知推送配置

通知由 **每个节点直接发送**，不依赖控制端在线：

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

> 添加或修改渠道后重启 `tenrein node` 生效。

---

## 15. 配置文件参考（config.toml）

位置：`~/.tenrein/config.toml`（Windows：`%APPDATA%\tenrein\config.toml`；可用 `TENREIN_HOME` 覆盖）。

```toml
[node]
name = "mac-a"
stall_minutes = 10            # RUNNING 状态无活动 N 分钟后标记为 STALLED（0 关闭）
history_days = 7
tmux = true                   # 自动发现已有 tmux 会话中的 harness
dsh_addr = "127.0.0.1:3080"   # DeepSeek Harness 本地 API 地址（设为 "off" 关闭）

[host]
scrollback = 5000
busy_policy = "queue"         # queue | reject
detach_on_hup = false         # 设为 true 后关闭本地终端窗口时 harness 继续后台运行

[network]
provider = "easytier"         # easytier | manual
port = 7433                   # mTLS 控制端口（仅绑定虚拟网卡与 localhost）
network_name = "tenrein-xxxx"
network_secret = "..."
peers = ["tcp://public.easytier.cn:11010"]
subnet = "10.144.144.0/24"
# listen_addrs = ["192.168.1.10"]      # 可选：manual 模式或局域网直连时指定内网 IP
# remote_nodes = ["192.168.1.20:7433"] # 可选：辅助控制端发现节点

[notify]
on = ["WAITING_APPROVAL", "WAITING_INPUT", "BLOCKED_QUOTA", "ERROR", "STOPPED"]
throttle_minutes = 5
quiet_hours = "23:00-08:00"
include_summary = false       # 默认不附带代码摘要以防推送泄露
muted = []

[ui]
lang = "auto"                 # auto | zh | en

[gui]
enabled = true                # 检测到 tenrein-gui-helper 时自动启用 GUI 发现
interactive = true            # 启用 GUI 按钮点击与文本输入（设为 false 退回只读）
# helper_path = "/path/to/tenrein-gui-helper"
poll_seconds = 5
vision_enable = false         # 默认关闭；无障碍规则无法判断时可选调用视觉模型
# vision_url = "https://api.openai.com/v1/chat/completions"
# vision_model = "gpt-4o-mini"
# vision_api_key = "sk-..."
vision_min_seconds = 60       # 单窗口最小调用间隔（秒）

[lights]
# listen = "127.0.0.1:7436"   # 可选：为 ESP32 等设备提供内网 HTTP/WS 红绿灯接口
# mqtt_broker = "192.168.1.5:1883"
mqtt_topic = "tenrein/lights"
# mqtt_user = ""
# mqtt_pass = ""

[web]
port = 7435                   # `tenrein web` 默认端口
# token = ""                  # 留空则每次启动自动生成随机令牌
```

---

## 16. 自定义规则包（Adapter Rule Pack）

内置规则包：`claude`、`codex`、`gemini`、`agy`、`dsh`、`generic`，以及 GUI 规则包 `antigravity-gui`、`claude-desktop`、`chatgpt-desktop`、`codex-desktop`。将自定义 `.yaml` 放到 `~/.tenrein/adapters/` 即可新增 harness 或覆盖内置规则：

```sh
trn adapter list
trn adapter test claude sample.txt
trn adapter reload
```

规则包字段包括 `detect`（命令名）、`hooks`（事件映射）、`screen`（去抖毫秒、摘要忽略正则）、`screen_rules`（按顺序匹配 `any`/`all`/`none`/`tail` 和 `extract`）、`actions`（按键与文本序列）、`resume`、`account`、`handoff`。

---

## 17. 开机自启、排障与彻底卸载

### 一键体检

```sh
trn tui [--lang zh|en]
trn desktop [--no-open]
trn web [--port 7435] [--token <t>] [--no-qr]
trn doctor
```

一次性检查版本、配置、本地节点、PKI 密钥/证书、名册、EasyTier 网络、规则包、所有 shim 与 hooks 状态。

### 常见问题

- **`node is not running`**：执行 `trn node run` 或 `trn node install-service`。
- **装了 shim 但看不到实例**：运行 `tenrein shim doctor` 确认 PATH 顺序并重开终端。
- **多机节点显示 `NODE_OFFLINE`**：在两侧运行 `tenrein net status` 确认 EasyTier 在线且互相能 ping 通虚拟 IP；确认目标节点已执行 `tenrein node join` 并重启过 `tenrein node`。
- **实时接入怎么退出**：按 **`Ctrl-]`**。
- **忘记了是否授权给某台设备**：`tenrein cert list` 查看，`tenrein cert revoke <id>` 立即吊销。

### 彻底卸载

```sh
tenrein uninstall           # 还原 PATH、移除 shim、清理 hooks、卸载自启服务（默认保留 ~/.tenrein 数据目录）
tenrein uninstall --purge   # 同时删除 ~/.tenrein（含密钥、名册、配置、历史）
```

---

## 18. 远程启动、结构化协议与浏览器扩展（M6 / v0.5）

### 远程启动 Harness（G10）

在主控制器或桌面/手机界面直接向任意在线远程节点拉起新的受管 AI 会话（需要证书具备 `spawn` 或 `admin` 权限，仅允许白名单内的 harness 名称，可在 `config.toml` 的 `node.launch_allowlist` 追加自定义命令）：

```sh
trn launch claude --node linux-build --dir /srv/my-app --prompt "先跑一下测试并总结失败原因" -y
```

也可直接在 `trn desktop` / `trn web` 顶栏点击 **「+ 新建会话」** 选择目标机器、Harness、协议模式与工作目录。

### 结构化协议适配器（FR-ADP-08）

除了经典 PTY 托管，TenRein 支持以类型化 JSON/JSON-RPC 事件直接驱动代理，彻底摆脱终端正则猜测：

- **ACP（Agent Client Protocol）**：`trn host --protocol acp -- <acp-agent>`
- **Claude Code stream-json**：`trn launch claude --protocol claude-json --dir ~/repo -y -- --output-format stream-json --input-format stream-json`
- **Codex JSONL**：`trn launch codex --protocol codex-json --dir ~/repo -y -- --json`

所有结构化会话统一暴露 `WAITING_APPROVAL` / `RUNNING` / `IDLE_DONE` / `BLOCKED_QUOTA` 状态与远程审批/发消息/中断操作。

### 浏览器扩展接入网页版 AI（FR-GUI-08）

支持把浏览器中打开的 **ChatGPT（chatgpt.com）、Claude（claude.ai）、Gemini（gemini.google.com）、DeepSeek（chat.deepseek.com）** 标签页统一纳入 TenRein 红绿灯调度板、桌面托盘与手机纯红绿灯小组件：

1. 在运行浏览器的机器上获取本机桥接令牌（桥接服务仅监听 `127.0.0.1:7437`，且仅放行浏览器扩展源，绝不对公网暴露）：
   ```sh
   tenrein browser token
   ```
2. 打开 Chrome / Edge / Brave 的 `chrome://extensions`，开启「开发者模式」→ 点击「加载已解压的扩展程序」→ 选择仓库下的 `extensions/browser/` 目录。
3. 点击浏览器工具栏上的 TenRein 扩展图标，粘贴令牌并点击 **Save & Connect**，已打开的网页版 AI 会话立即出现在 `trn ls` / `trn tui` / `trn desktop` / `trn web` 中。
