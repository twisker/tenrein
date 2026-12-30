# TenRein 产品需求文档（PRD）

| 项目 | 内容 |
|---|---|
| 产品名 | **TenRein**（十驾）：取自「驽马十驾，功在不舍」。Ten 对应「十」，Rein（缰绳）对应「驾」，意思是一人执缰，驾驭多个 harness |
| 仓库名 | `tenrein` |
| 命令行程序 | `tenrein`，短别名 `trn`（避开 Unix 自带的 `tr`）|
| 文档版本 | v1.0（草案）|
| 日期 | 2026-12-30 |
| 状态 | 待评审 |
| 许可证（建议）| Apache-2.0 |

---

## 0. 一句话描述

**TenRein 是一个去中心化、跨平台的 AI Harness 控制台**：在一个命令行界面（以后也有 GUI 和手机网页）里，查看并操控分布在多台机器上、已经启动的 CLI 或 GUI 类 AI 编程工具（Claude Code、Codex、Antigravity、Gemini CLI、DeepSeek Harness、ChatGPT……）。可以看状态、回复、批准、中断、换账号、换一个 harness 接着干，**不需要远程桌面，也不需要中心服务器**。

---

## 1. 背景与问题

### 1.1 现状

重度 AI 编程用户经常同时运行多个 harness：

- 有的独立负责一个项目，有的两三个协作同一个项目的不同任务；
- 分布在多台实体机或云服务器上，系统有 macOS、Windows、Linux；
- 每台机器的登录账号各自独立，不一定相同；
- 既有 CLI（Claude Code、Codex、Antigravity CLI……），也有 GUI（Antigravity、Claude 桌面版、ChatGPT……），还有本地 Web 形态（DeepSeek Harness）。

现在的管理方式是：通过 UU 远程、ToDesk 之类的远程桌面逐台登录查看和操作。

### 1.2 痛点

| # | 痛点 | 影响 |
|---|---|---|
| P1 | 远程桌面大多只允许一条连接，切换机器很繁琐 | 管理成本随机器数线性上升 |
| P2 | 只想知道“进度如何、要不要我介入”，却得逐台登录 | 等待和切换浪费大量时间；agent 在等人工确认时白白空转 |
| P3 | 发现额度用完、出错之后，处理动作（换号、换 harness）要远程手工完成 | 恢复慢 |
| P4 | 现有开源方案只覆盖其中一部分：只管单机、只能看状态（红绿灯）、或者必须由它来启动 harness、或者依赖中心服务 | 找不到一站式方案 |

### 1.3 竞品与差异（详见第 15 节）

现有方案（Happy、Paseo、p2pmux、Drover、Agent Deck、VibeTunnel、AionUi、cc-switch……）都**做不到同时满足**以下几点：多机 + 多家 harness + 同时支持 CLI 和 GUI + 接管已经在跑的实例 + 运维操作 + 不要中心服务器。这正是 TenRein 的定位。

---

## 2. 产品原则

1. **去中心化**：没有必须长期在线的服务器。状态存在各节点上，控制端不存状态，可以随时关机或迁移。
2. **接入无感**：不改变用户启动 harness 的习惯，不要求手工套 tmux。
3. **通用**：不针对特定应用或特定系统写死逻辑。harness 支持通过**适配器与规则包**扩展；macOS、Windows、Linux 都是一等公民。
4. **出错时不碍事**：TenRein 的任何组件出故障，最多是“这一次没接入”，绝不能妨碍 harness 正常使用。
5. **默认安全**：远程输入等同于远程执行代码，所以默认最小权限、危险操作二次确认、全程审计、凭据不离开本机。
6. **轻量**：单一二进制，命令行优先；不做第二个远程桌面。

---

## 3. 目标与非目标

### 3.1 目标

| 编号 | 目标 | 版本 |
|---|---|---|
| G1 | 在一个 TUI 里聚合所有节点、所有 harness 实例的实时状态（运行中 / 等人工 / 已完成 / 额度耗尽 / 出错 / 已停止）| v0.1 |
| G2 | 远程处理 CLI 实例：回复、批准或拒绝、中断、实时接入终端 | v0.1 |
| G3 | CLI harness 通过入口替换实现无感接入，支持 macOS、Linux 和 Windows（PowerShell / CMD）| v0.1 |
| G4 | 基于 EasyTier 去中心化组网；控制端可随时关机或迁移；节点直接推送通知 | v0.1 |
| G5 | 账号 profile 管理与一键换号重启；额度耗尽时生成交接包，换另一个 harness 接着干 | v0.2 |
| G6 | 接入本地 Web 形态的 harness（DeepSeek Harness）| v0.2 |
| G7 | GUI harness **只读**接入（状态识别），覆盖三大系统 | v0.3 |
| G8 | 手机网页控制端 | v0.3 |
| G9 | GUI harness **交互**接入；桌面 GUI 控制端 | v0.4 |
| G10 | 远程启动 harness | v0.5+ |

### 3.2 非目标（当前阶段不做）

- 远程桌面（整屏画面、完整键鼠控制）。
- harness 之间的任务编排、自动拆分任务（不和 Vibe Kanban 这类工具竞争）。
- 用账号池自动轮换来规避厂商额度。只提供**人工确认的**账号切换。
- 托管或代理模型 API 流量。
- 多人、多租户协作（v1 只面向单个用户的多台设备）。

---

## 4. 目标用户与典型场景

### 4.1 用户画像

- **主要用户**：同时使用 3–20 个 harness 实例、跨 2–10 台机器的独立开发者或技术负责人。
- **次要用户**：小团队中负责维护共享 agent 机器的工程师（v1 只支持单一所有者）。

### 4.2 典型场景

| 编号 | 场景 | 期望体验 |
|---|---|---|
| S1 | 早上打开 TUI，想知道各 harness 的进度 | 一屏看到所有节点和实例，红绿灯加一行最新进展 |
| S2 | 收到手机推送：“节点 B / codex@proj-x 请求执行 `rm -rf build/`” | 在 TUI 选中这个实例，查看上下文后按 `a` 批准 |
| S3 | 某个 Claude Code 实例提示额度耗尽 | 实例显示红灯闪烁，按 `s` 换到同一台机器上的另一个账号，原地带上下文重启，自动继续 |
| S4 | 某个 harness 的所有账号都没额度了 | 按 `h` 生成交接包，在同一目录下用 Codex 接着干 |
| S5 | 要临时手动指导某个 agent | 按 `t` 打开实时终端，像本地一样输入；退出后 agent 继续自主运行 |
| S6 | 换了一台电脑，或者出差用另一台笔记本 | 用根密钥签发新设备证书，打开 TUI 后状态完整呈现 |
| S7 | Windows 机器上的 Antigravity GUI 在等待确认 | （v0.3）TUI 显示黄灯并附窗口截图；（v0.4）可以远程点“批准” |

---

## 5. 术语

| 术语 | 含义 |
|---|---|
| Harness | 一个 AI 编程工具的运行实体，比如 Claude Code CLI、Codex CLI、Antigravity GUI、DeepSeek Harness |
| 实例（Instance）| 正在运行的某个 harness 进程或窗口 |
| 节点（Node）| 一台装了 `tenrein node` 守护进程的机器 |
| 控制端（Controller）| 用户用来查看和操作的客户端，比如 `tenrein tui`；以后还有手机网页和桌面 GUI |
| 入口替换（Shim）| 放在 PATH 最前面、和 harness 同名的程序，负责把真实 harness 放进托管 PTY 里启动 |
| 托管进程（Host）| `tenrein host`：持有 PTY、透传终端、维护虚拟屏幕的进程 |
| 适配器（Adapter）| 针对某类 harness 的状态识别与操作实现 |
| 规则包（Rule Pack）| 用 YAML 描述的适配器配置，新增 harness 时可以不写代码 |
| 根密钥（Root Key）| 用户唯一的信任根，用来签发设备证书和节点名册 |
| 名册（Roster）| 签过名的节点列表和吊销名单，在各节点之间同步 |

---

## 6. 系统概览

### 6.1 组件

所有组件都在同一个二进制 `tenrein` 里，用子命令区分：

| 组件 | 子命令 | 运行位置 | 职责 |
|---|---|---|---|
| 节点守护进程 | `tenrein node` | 每台机器常驻（系统服务）| 发现实例、运行适配器、存储状态、对外提供控制接口、推送通知、同步名册 |
| 入口替换 | `tenrein shim` | 安装到入口替换目录 | 被当作 `claude`、`codex` 等命令调用，转交给 host |
| 托管进程 | `tenrein host` | 每个 CLI 实例一个 | PTY 或 ConPTY、终端透传、虚拟屏幕、接收注入的输入 |
| hooks 接收端 | `tenrein hook` | 由 harness 的 hooks 调用 | 把 hook 事件通过本地 IPC 交给节点守护进程 |
| 控制端 TUI | `tenrein tui` | 用户当前使用的任意设备 | 聚合展示、发出操作 |
| GUI 辅助进程 | `tenrein-gui-helper` | 有 GUI harness 的节点（v0.3+）| 读取无障碍树、截窗口图、执行输入（每个系统用原生实现）|

### 6.2 部署拓扑

```mermaid
flowchart TB
  subgraph Ctl["控制端（不存状态，可以多个，随时关机）"]
    T1["笔记本：tenrein tui"]
    T2["v0.3：手机网页"]
  end
  subgraph ET["EasyTier 虚拟内网（去中心化，P2P 打洞，失败时走公共或自建中继）"]
    A["节点 A：macOS\nnode + host 会话 + gui-helper"]
    B["节点 B：Windows\nnode + ConPTY 会话 + gui-helper"]
    C["节点 C：Linux 云服务器\nnode + host 会话"]
  end
  P["推送服务：Bark / ntfy / 飞书 / 企业微信 / Telegram / Webhook"]
  T1 <-->|"mTLS + WebSocket"| A & B & C
  T2 <--> A & B & C
  A <-.->|"名册 / 吊销名单同步"| B
  B <-.-> C
  A & B & C -->|"直接推送"| P
```

### 6.3 单机内部结构

```mermaid
flowchart LR
  U["用户在 PowerShell / CMD / zsh 里输入 claude"] --> S["入口替换程序 claude(.exe)"]
  S --> H["tenrein host\nPTY / ConPTY + 虚拟屏幕"]
  H --> R["真实的 claude"]
  R -->|"hooks"| K["tenrein hook"]
  H <-->|"本地 IPC"| N["tenrein node"]
  K -->|"本地 IPC"| N
  N <-->|"HTTP / WebSocket"| D["DeepSeek Harness\n127.0.0.1:3080"]
  N <-->|"stdio JSON"| G["gui-helper\nAX / UIA / AT-SPI"]
  N <-->|"mTLS，只监听 EasyTier 网卡"| X["远端控制端"]
```

本地 IPC：Unix 上用 Unix socket，Windows 上用命名管道，只允许当前用户访问。

---

## 7. 功能需求

优先级：**P0** = MVP（v0.1）必须有；**P1** = v0.2；**P2** = v0.3 及以后。

### 7.1 组网与连接（FR-NET）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-NET-01 | 默认网络层为 **EasyTier**。TenRein 不依赖用户自有服务器，可以用 EasyTier 公共共享节点或任意一个可达的 peer 引导组网 | P0 |
| FR-NET-02 | `tenrein net init`：生成或导入 EasyTier 网络名和密钥，输出 EasyTier 配置（TOML）和各平台的启动或服务注册指引 | P0 |
| FR-NET-03 | `tenrein net status`：通过 `easytier-cli` 检查本机是否在网、虚拟 IP、各 peer 的连接类型（P2P 还是中继）和延迟 | P0 |
| FR-NET-04 | 节点控制端口（默认 `7433/tcp`）**只绑定 EasyTier 虚拟网卡和 localhost**，绝不监听公网网卡 | P0 |
| FR-NET-05 | 寻址不依赖固定 IP：名册记录节点公钥和最近地址，节点之间同步地址变化。控制端可以扫描 EasyTier 的 peer 列表找到候选地址，再**用公钥验证身份** | P0 |
| FR-NET-06 | 网络层抽象成接口，后续支持 Tailscale（tsnet）、局域网直连、手动指定地址 | P1 |
| FR-NET-07 | 可选：由 tenrein node 托管 easytier-core 子进程（内置下载、配置、启停），实现“一条命令装好” | P1 |
| FR-NET-08 | 节点离线时，控制端显示 `NODE_OFFLINE` 和最后在线时间，节点恢复后自动重连 | P0 |

### 7.2 身份、授权与审计（FR-SEC）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-SEC-01 | `tenrein key init`：生成用户**根密钥**（Ed25519），支持口令加密保存和导出备份 | P0 |
| FR-SEC-02 | 设备证书：用根密钥签发**控制端证书**，内容包括设备名、权限范围、有效期，以及可选的节点或实例限定 | P0 |
| FR-SEC-03 | 节点加入：在节点上执行 `tenrein node join`，生成节点密钥并显示**一次性配对码**（同时给出二维码和文本）；在持有根密钥的控制端执行 `tenrein node approve <code>`，把节点写进名册 | P0 |
| FR-SEC-04 | 名册（节点列表 + 吊销名单 + 版本号）由根密钥签名，节点之间同步，版本号高的覆盖低的。新控制端只要连上任意一个节点就能拿到完整名册 | P0 |
| FR-SEC-05 | 控制端与节点之间用 **mTLS**，双方互相校验证书链 | P0 |
| FR-SEC-06 | 权限范围：`read`、`input`、`approve`、`interrupt`、`account`、`handoff`、`spawn`、`admin`。节点在服务端强制检查 | P0 |
| FR-SEC-07 | 危险操作（中断、换号、交接、启动新进程）需要控制端二次确认 | P0 |
| FR-SEC-08 | 每个节点在本地写**只追加**的审计日志（时间、证书 ID、操作、目标、结果），可以远程查询 | P0 |
| FR-SEC-09 | 吊销：`tenrein cert revoke <id>` 写进吊销名单并同步，被吊销的证书立即失效 | P0 |
| FR-SEC-10 | 账号凭据和 harness 令牌**永不经过网络传输**，TenRein 的任何数据通道都不包含它们 | P0 |
| FR-SEC-11 | 支持把根密钥保存在硬件密钥上（FIDO2 / PIV）| P2 |

### 7.3 无感接入：入口替换与托管进程（FR-SHIM）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-SHIM-01 | `tenrein shim install <harness...>` / `uninstall`：在入口替换目录生成同名入口，并把这个目录**放到 PATH 最前面**；`uninstall` 完全复原 | P0 |
| FR-SHIM-02 | **一个二进制顶替多个命令**：根据被调用时的名字（argv[0]）判断要代理哪个程序。Unix 用符号链接；Windows 复制或硬链接成 `claude.exe`、`codex.exe` 等 | P0 |
| FR-SHIM-03 | **实时查找真实程序**：每次都在 PATH 中跳过入口替换目录，按平台规则（Windows 遵循 PATHEXT）找到下一个同名可执行文件，包括 npm 生成的 `.cmd` / `.ps1`。用环境变量防止自己调用自己 | P0 |
| FR-SHIM-04 | **透明**：终端切到 raw 模式双向透传；窗口尺寸变化同步（Unix 的 SIGWINCH，Windows 的 ConPTY Resize）；信号和退出码透传；环境变量和工作目录保持不变 | P0 |
| FR-SHIM-05 | **出错时退回原样**：host 初始化的任何一步失败（PTY 创建失败、IPC 不可用等），都直接启动真实程序，并在本地日志记一条警告 | P0 |
| FR-SHIM-06 | **非交互调用直接放行**：stdin 或 stdout 不是终端时（管道、脚本、`claude -p ...`），不创建 PTY，直接启动真实程序，以保证管道语义不变；这种情况只靠 hooks 以只读方式登记 | P0 |
| FR-SHIM-07 | 节点守护进程没运行时，host 照常工作，守护进程启动后再补注册 | P0 |
| FR-SHIM-08 | 虚拟屏幕：host 内置终端模拟器，维护当前屏幕和滚动缓冲（默认 5000 行），供状态识别和远程查看 | P0 |
| FR-SHIM-09 | 输入注入：节点可以向 PTY 写入文本和按键序列。本地 500ms 内有按键时，远程输入进入队列或被拒绝，可配置 | P0 |
| FR-SHIM-10 | 实时接入：多个远程控制端可以同时只读或读写接入同一个会话，看到的画面与本地一致 | P0 |
| FR-SHIM-11 | **Windows 支持**：基于 ConPTY（要求 Windows 10 1809+），支持在 **PowerShell 5.1 / 7 和 CMD** 中启动；正确处理 win32-input-mode、UTF-8 代码页、东亚字符宽度 | P0 |
| FR-SHIM-12 | Windows 的 PATH 顺序是“系统 PATH 在前、用户 PATH 在后”。安装时要检测真实 harness 所在的位置，确保入口替换目录排在它前面：真实程序在用户 PATH 里时，改用户 PATH 即可；在系统 PATH 里时，提示需要管理员权限，或者在 PowerShell profile 里加函数兜底 | P0 |
| FR-SHIM-13 | `tenrein shim doctor`：检查每个 harness 实际会命中谁（入口替换还是真实程序）、PATH 顺序、是否会自己调用自己 | P0 |
| FR-SHIM-14 | 脱离终端继续运行：关闭终端窗口后，harness 在后台继续，之后可以本地或远程重新接入 | P1 |
| FR-SHIM-15 | 没经过入口替换、已经在运行的历史实例：用 hooks 和会话日志**只读**登记。可选用系统级注入作为补充（macOS 用 AppleScript 驱动 Terminal 或 iTerm，Windows 用 UIA 操作 Windows Terminal）| P2 |

### 7.4 实例发现与状态识别（FR-STATE）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-STATE-01 | 实例来源：host 会话（主要）、本地 Web 类 harness 端口探测、tmux 会话（兼容）、GUI 窗口枚举（v0.3）、进程扫描（只读兜底）| P0 / P1 / P2 |
| FR-STATE-02 | 实例元数据：harness 类型、节点、工作目录或项目、git 分支、账号 profile、模型（能识别时）、启动时间、接入等级、能力列表 | P0 |
| FR-STATE-03 | 统一状态机，见第 9 节 | P0 |
| FR-STATE-04 | 信号融合，优先级为：hooks 事件 > 结构化 API > 会话日志 > 屏幕规则 > 进程状态。冲突时取优先级高的，并记录状态的“来源” | P0 |
| FR-STATE-05 | 屏幕规则引擎：在虚拟屏幕上执行规则包里的正则或关键字匹配，带去抖（默认 800ms）和最小持续时间 | P0 |
| FR-STATE-06 | 进度摘要：取最近一条 agent 消息、当前工具调用、最近 N 行输出，生成一行摘要 | P0 |
| FR-STATE-07 | 卡住检测：RUNNING 状态下超过 N 分钟（可配置）没有任何输出也没有任何事件，标记为 `STALLED` 提示 | P1 |
| FR-STATE-08 | 状态历史：每个实例保留最近 7 天的状态变化，存在本机 SQLite | P0 |
| FR-STATE-09 | `tenrein hook` 支持各 harness 的 hook 载荷格式，并提供 `tenrein hook install <harness>`，自动把 hook 配置写进对应 harness 的配置文件（可回滚）| P0 |

### 7.5 适配器框架（FR-ADP）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-ADP-01 | 适配器接口包括：识别、状态识别、可用操作、执行操作、额度识别、交接上下文提取 | P0 |
| FR-ADP-02 | **规则包**：用 YAML 声明识别方式、状态规则、按键映射、恢复会话参数、账号环境变量，新增 harness 无需改代码（规格见第 12 节）| P0 |
| FR-ADP-03 | 内置 CLI 规则包：Claude Code、Codex、Antigravity CLI、Gemini CLI、通用 CLI | P0 |
| FR-ADP-04 | 本地 API 适配器：DeepSeek Harness（`npx @deepseek-ai/dsh`，默认 `127.0.0.1:3080`）。通过它的本地 HTTP / WebSocket 接口读状态、发消息；如果接口不稳定，就提供一个 dsh 插件主动推事件 | P1（M0 先做技术验证）|
| FR-ADP-05 | tmux 兼容适配器：接管已有的 tmux 会话（capture-pane / send-keys）| P1 |
| FR-ADP-06 | GUI 适配器框架（见 7.11）| P2 |
| FR-ADP-07 | 规则包热加载，支持用户目录覆盖内置规则；`tenrein adapter test <pack> <样例文本>` 用于调试规则 | P0 |
| FR-ADP-08 | 结构化协议适配器（Codex app-server、ACP、Claude Agent SDK），供 v0.5 的“由 TenRein 启动”使用 | P2 |

### 7.6 远程操作（FR-ACT）

| 编号 | 操作 | 说明 | 所需权限 | 优先级 |
|---|---|---|---|---|
| FR-ACT-01 | 查看 | 状态、摘要、最近输出或屏幕快照、状态历史 | read | P0 |
| FR-ACT-02 | 发送消息 | 向实例发送一段文本并回车 | input | P0 |
| FR-ACT-03 | 批准 / 拒绝 | 按适配器的映射响应权限确认 | approve | P0 |
| FR-ACT-04 | 继续 | 发送规则包定义的“继续”指令 | input | P0 |
| FR-ACT-05 | 中断 | Esc 或 Ctrl-C（按适配器定义），需要二次确认 | interrupt | P0 |
| FR-ACT-06 | 实时接入 | 全屏交互终端，`Ctrl-]` 退出（可配置）| input | P0 |
| FR-ACT-07 | 批量操作 | 对多个实例批量批准或发同一条消息 | 同单个操作 | P1 |
| FR-ACT-08 | 换号重启 | 见 7.7 | account | P1 |
| FR-ACT-09 | 交接 | 见 7.8 | handoff + spawn | P1 |
| FR-ACT-10 | 并发控制 | 多个控制端同时操作同一个待审批项时，先到先得，其余收到“已被处理” | — | P0 |

所有操作都要写审计日志（FR-SEC-08）。

### 7.7 账号 Profile（FR-ACCT）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-ACCT-01 | 每个节点、每种 harness 维护多个账号 profile。每个 profile 对应一套独立的配置目录或凭据文件，例如 Claude Code 用 `CLAUDE_CONFIG_DIR`、Codex 用 `CODEX_HOME`、dsh 用 `~/.dsh/.credentials.yaml`，具体方式由规则包声明 | P1 |
| FR-ACCT-02 | `tenrein account add <harness> --name <n>`：在本机以隔离的配置目录启动一次登录流程。v1 登录必须在本机完成；如果 harness 支持设备码登录，可以远程触发，再到手机上完成 | P1 |
| FR-ACCT-03 | 换号重启：host 结束子进程 → 换上新 profile 的环境变量 → 带恢复会话参数在**同一个终端窗口里原地**重启 → 自动发送“继续”。用户本地看到的窗口不变 | P1 |
| FR-ACCT-04 | 额度看板：按 profile 记录最近一次额度耗尽的时间和识别到的恢复时间（能解析时），换号时优先推荐可用的 profile | P1 |
| FR-ACCT-05 | 合规提示：首次使用换号功能时提示用户遵守各厂商服务条款；**不提供无人值守的自动轮换** | P1 |

### 7.8 交接：换一个 harness 接着干（FR-HANDOFF）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-HANDOFF-01 | 生成交接包：`task.md`（原始目标、已完成的步骤、当前计划和 TODO、最后结论，从会话日志和屏幕缓冲中提取）、`git.txt`（分支、status、diff 统计）、`context.json`（工作目录、来源 harness、账号、时间）| P1 |
| FR-HANDOFF-02 | 在同一节点、同一目录里，经 host 新开一个托管会话启动目标 harness，把交接包作为第一条提示注入 | P1 |
| FR-HANDOFF-03 | 交接前可以在控制端预览和编辑 `task.md` | P1 |
| FR-HANDOFF-04 | 新开的会话对应的本地终端窗口：v1 在后台运行（可以本地或远程接入），可选择在本地新开一个终端窗口 | P1 |

### 7.9 通知（FR-NOTIFY）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-NOTIFY-01 | 节点**直接**推送通知，不依赖控制端在线 | P0 |
| FR-NOTIFY-02 | 推送渠道插件：Bark、ntfy、飞书机器人、企业微信机器人、Telegram Bot、通用 Webhook | P0（前三个）/ P1（其余）|
| FR-NOTIFY-03 | 触发条件可配置：默认在进入 `WAITING_*`、`BLOCKED_QUOTA`、`ERROR`、`STOPPED`（非正常退出）时推送；`IDLE_DONE` 可选 | P0 |
| FR-NOTIFY-04 | 节流与静默：同一实例同一状态 N 分钟内只推一次；可以按实例静音；支持免打扰时段 | P0 |
| FR-NOTIFY-05 | 推送配置用名册同步到所有节点（推送密钥加密后再同步）| P1 |
| FR-NOTIFY-06 | 通知里带深链接或实例 ID，方便在 TUI 里直接跳转 | P1 |
| FR-NOTIFY-07 | 硬件红绿灯：提供本地或局域网的事件订阅接口（WebSocket / MQTT），可以接 ESP32 之类的设备 | P2 |

### 7.10 命令行控制端（FR-TUI / FR-CLI）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-TUI-01 | 布局：左边是 节点 → 实例 树（红绿灯、harness 图标、项目名、账号）；右边是详情（状态、摘要、最近输出、可用操作）；底部是快捷键提示 | P0 |
| FR-TUI-02 | 默认按“需要我”排序：黄灯和红灯排在最前，然后是运行中、已完成 | P0 |
| FR-TUI-03 | 快捷键：`a` 批准、`d` 拒绝、`i` 输入消息、`c` 继续、`x` 中断、`t` 实时接入、`s` 换号、`h` 交接、`/` 过滤、`?` 帮助 | P0 |
| FR-TUI-04 | 视图切换：按节点 / 按项目 / 按 harness / 只看需要我的 | P0 |
| FR-TUI-05 | 启动时并行连接所有节点，**首屏 2 秒内**显示已连上的节点，其余逐个补上 | P0 |
| FR-CLI-01 | 非交互命令（方便写脚本）：`tenrein ls`、`tenrein show <id>`、`tenrein send <id> <text>`、`tenrein approve <id>`、`tenrein deny <id>`、`tenrein interrupt <id>`、`tenrein attach <id>`、`tenrein watch`，都支持 `--json` | P0 |
| FR-CLI-02 | 实例 ID 支持简写和模糊匹配（例如 `B/codex@proj-x`）| P0 |
| FR-TUI-06 | 界面支持中文和英文（跟随系统语言，可配置）| P0 |
| FR-TUI-07 | Windows 上在 Windows Terminal、PowerShell、CMD（conhost）里都能正常显示 | P0 |

### 7.11 GUI Harness 支持（FR-GUI）

要求**通用**，不针对特定应用写死逻辑，三大系统都支持。

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-GUI-01 | GUI 辅助进程用各系统原生实现：**macOS** 用 Swift，调用 AX（无障碍接口）和 ScreenCaptureKit；**Windows** 用 C# / .NET，调用 UI Automation 和 Windows.Graphics.Capture；**Linux** 调用 AT-SPI，X11 下截图，Wayland 下通过 xdg-desktop-portal 截图（尽力而为）。与节点守护进程之间用 stdio JSON 通信 | P2 |
| FR-GUI-02 | 窗口识别：在规则包里按进程名、Bundle ID 或 AppUserModelID、窗口标题匹配 | P2 |
| FR-GUI-03 | 只读状态识别（v0.3）：在无障碍树的文本上执行规则；规则无法判断时，可选调用视觉模型对截图分类（用户自己提供 API，默认关闭，限制频率）| P2 |
| FR-GUI-04 | 查看：单窗口截图，按需刷新，默认不推送连续画面 | P2 |
| FR-GUI-05 | 交互（v0.4）：通过无障碍接口定位输入框或按钮并执行；不行时退回到窗口相对坐标加模拟键鼠 | P2 |
| FR-GUI-06 | 系统权限引导：macOS 的辅助功能和屏幕录制授权；Windows 上提示 UIPI（非管理员进程不能操作管理员窗口）；Linux 上提示 Wayland 的限制 | P2 |
| FR-GUI-07 | 内置 GUI 规则包的初始范围：Antigravity、Claude 桌面版、ChatGPT 桌面版、Codex 桌面版（如果存在），规则包由社区持续扩展 | P2 |
| FR-GUI-08 | 浏览器里的 harness（例如网页版 ChatGPT）：通过浏览器扩展接入 | P2（v0.5+）|

### 7.12 安装、运维与升级（FR-OPS）

| 编号 | 需求 | 优先级 |
|---|---|---|
| FR-OPS-01 | 一行安装：Unix 用 `curl ... \| sh`；Windows 用 PowerShell 的 `irm ... \| iex`，同时提供 Scoop / winget / Homebrew 包（P1）| P0 |
| FR-OPS-02 | `tenrein node install-service`：macOS 用 launchd（用户级），Linux 用 systemd（用户级），Windows 用**登录时运行的计划任务**。之所以不用 Windows 服务，是因为服务运行在 Session 0，看不到用户的 GUI 和终端会话 | P0 |
| FR-OPS-03 | `tenrein doctor`：一次性检查 EasyTier、名册、证书、PATH 和入口替换、hooks、端口、GUI 权限 | P0 |
| FR-OPS-04 | 日志：分级的滚动日志，`tenrein logs [-f]` | P0 |
| FR-OPS-05 | 自升级：`tenrein self-update`，校验签名；可以由控制端对指定节点发起（需要 admin 权限）| P1 |
| FR-OPS-06 | 完全卸载：`tenrein uninstall` 恢复 PATH、移除 hooks、服务和数据目录（数据目录默认保留，可选删除）| P0 |
| FR-OPS-07 | 配置文件用 TOML：`~/.tenrein/config.toml`（Windows 上是 `%APPDATA%\tenrein\config.toml`）| P0 |

---

## 8. 非功能需求

| 类别 | 要求 |
|---|---|
| **平台** | macOS 13+（arm64 / x64）；Windows 10 1809+ / 11（x64 / arm64），**PowerShell 5.1 / 7 和 CMD**；Linux（x64 / arm64，glibc 和 musl）|
| **透明度** | 经过入口替换后，按键回显的额外延迟 p99 < 5ms；harness 的界面渲染与直接运行**肉眼无差异** |
| **资源** | 每个 host 常驻内存 < 20MB，空闲时 CPU < 0.5%；节点守护进程内存 < 60MB |
| **性能** | 状态变化从发生到出现在控制端 p95 < 1.5s（直连）或 < 3s（中继）；TUI 首屏 < 2s |
| **可靠性** | 出错时退回原样（FR-SHIM-05）；守护进程崩溃后由系统服务自动拉起，host 会话不受影响；控制端断线不影响任何 harness |
| **规模** | 单个控制端支持 ≥ 20 个节点、≥ 100 个实例 |
| **安全** | 见第 13 节；默认不监听公网网卡；所有远程通道都是 mTLS |
| **隐私** | **默认没有任何遥测**；除用户配置的推送渠道外，不向任何第三方发送数据 |
| **可移植** | 单一静态二进制（Go，不依赖 cgo；SQLite 用纯 Go 实现）；GUI 辅助进程按平台单独分发 |
| **国际化** | 中文和英文 |
| **可扩展** | 规则包和推送渠道插件化；控制协议有版本号，向后兼容 |

**技术选型（建议）**：

| 部分 | 选型 |
|---|---|
| 主体语言 | Go |
| PTY | `creack/pty`（Unix）、`charmbracelet/x/conpty` 或 `aymanbagabas/go-pty`（Windows ConPTY）|
| 虚拟终端 | `charmbracelet/x/vt` |
| TUI | Bubble Tea / Lip Gloss |
| 存储 | `modernc.org/sqlite` |
| 控制协议 | 基于 WebSocket 的 JSON-RPC 2.0；PTY 流走二进制帧 |
| GUI 辅助进程 | Swift / C# / Go + AT-SPI |

---

## 9. 状态模型

### 9.1 状态与红绿灯

| 状态 | 灯色 | 含义 | 默认推送 |
|---|---|---|---|
| `RUNNING` | 🟢 | 正在工作 | 否 |
| `WAITING_APPROVAL` | 🟡 | 等待权限确认（执行命令、写文件等）| **是** |
| `WAITING_INPUT` | 🟡 | 等待用户回答或确认计划 | **是** |
| `IDLE_DONE` | 🔵 | 本轮完成，等待新任务 | 可选 |
| `STALLED` | 🟠 | 长时间没有输出（疑似卡住）| 可选 |
| `BLOCKED_QUOTA` | 🔴（闪烁）| 额度或限流耗尽 | **是** |
| `ERROR` | 🔴 | 出错 | **是** |
| `STOPPED` | ⚫ | 进程已退出（区分正常退出和异常退出）| 异常时推送 |
| `UNKNOWN` | ⚪ | 信号不足 | 否 |
| `NODE_OFFLINE` | ⚪（虚线）| 所在节点离线 | 节点长时间离线时推送 |

### 9.2 状态转换

```mermaid
stateDiagram-v2
  [*] --> RUNNING: 会话启动
  RUNNING --> WAITING_APPROVAL: 收到权限请求
  RUNNING --> WAITING_INPUT: 提问或等计划确认
  RUNNING --> IDLE_DONE: 本轮结束
  RUNNING --> BLOCKED_QUOTA: 识别到额度耗尽
  RUNNING --> ERROR: 识别到错误
  RUNNING --> STALLED: 超时无输出
  STALLED --> RUNNING: 恢复输出
  WAITING_APPROVAL --> RUNNING: 已批准或已拒绝
  WAITING_INPUT --> RUNNING: 已回复
  IDLE_DONE --> RUNNING: 收到新任务
  BLOCKED_QUOTA --> RUNNING: 换号或额度恢复
  ERROR --> RUNNING: 重试
  RUNNING --> STOPPED: 进程退出
  IDLE_DONE --> STOPPED: 进程退出
  STOPPED --> [*]
```

---

## 10. 数据模型与控制协议

### 10.1 核心实体

```text
Node      { id(pubkey 指纹), name, os, arch, version, labels[], addrs[], last_seen }
Instance  { id, node_id, harness, kind: cli|web|gui, adapter, attach_level: A|B|C|D,
            attach_ref: {host_session|api_url|tmux_target|window_id|pid},
            cwd, project, git_branch, account_profile, model, started_at, capabilities[] }
State     { instance_id, status, source: hook|api|log|screen|process|gui, reason,
            since, summary, excerpt }
Event     { id, ts, instance_id, type, payload }
Action    { id, ts, instance_id, verb, args, cert_id, confirm, result, error }
Profile   { id, node_id, harness, name, env{}, last_quota_block_at, reset_at }
Roster    { version, root_pubkey, nodes[], revoked_certs[], notify_config(enc), sig }
Cert      { id, device_name, pubkey, scopes[], node_filter[], not_before, not_after, sig }
```

### 10.2 控制协议（JSON-RPC 2.0 over WebSocket，mTLS）

| 方法 | 说明 |
|---|---|
| `node.info` | 节点信息与能力 |
| `roster.get` / `roster.push` | 拉取或推送名册（同步）|
| `instance.list` | 实例列表与当前状态 |
| `instance.subscribe` | 订阅状态和事件流（服务端主动推送）|
| `instance.snapshot` | 屏幕快照或截图、最近输出 |
| `instance.history` | 状态历史 |
| `action.send` / `action.approve` / `action.deny` / `action.continue` / `action.interrupt` | 交互类操作 |
| `session.attach` | 建立 PTY 双向流（二进制帧）|
| `account.list` / `account.switch` | 账号相关 |
| `handoff.preview` / `handoff.execute` | 交接 |
| `audit.query` | 查询审计日志 |

---

## 11. 命令行规格（汇总）

```text
tenrein key init | export | import
tenrein cert issue <device> --scopes ... [--nodes ...] [--ttl ...] | list | revoke <id>
tenrein net init | status
tenrein node join | approve <code> | list | remove <id> | install-service | run
tenrein shim install <harness...> | uninstall [<harness...>] | doctor | list
tenrein hook install <harness> | uninstall <harness>     # 由 harness 调用时：tenrein hook --harness <h>
tenrein host -- <command> [args...]                      # 一般由入口替换程序自动调用
tenrein adapter list | test <pack> <sample> | reload
tenrein account add|list|remove <harness> ...
tenrein tui
tenrein ls | show | send | approve | deny | continue | interrupt | attach | watch   [--json]
tenrein notify add <channel> ... | test | list
tenrein doctor | logs [-f] | self-update | uninstall | version
```

---

## 12. 规则包规格（示例）

```yaml
# ~/.tenrein/adapters/codex.yaml
id: codex
kind: cli
detect:
  shim_names: [codex]
  process_names: [codex, codex.exe]
hooks:
  installer: codex            # 由 tenrein hook install codex 写进 hooks 配置
  event_map:
    Stop: IDLE_DONE
    PermissionRequest: WAITING_APPROVAL
screen_rules:                 # 屏幕规则，按顺序匹配，带去抖
  - state: WAITING_APPROVAL
    any: ["Allow command\\?", "\\[y/N\\]"]
  - state: BLOCKED_QUOTA
    any: ["usage limit", "rate limit", "\\b429\\b"]
    extract:
      reset_at: "try again (?:at|in) (?P<v>[^.\\n]+)"
  - state: RUNNING
    any: ["esc to interrupt"]
actions:
  approve:   { keys: ["y", "Enter"] }
  deny:      { keys: ["n", "Enter"] }
  continue:  { text: "continue", submit: true }
  interrupt: { keys: ["Escape"] }
resume:
  args: ["resume", "--last"]
account:
  env: CODEX_HOME             # 每个 profile 的目录
handoff:
  transcript_glob: "${CODEX_HOME}/sessions/**/*.jsonl"
```

> 规则包中的具体提示文本、hook 事件名、恢复会话参数，要随各 harness 的版本一起维护。规则包支持 `min_version` / `max_version` 字段。

---

## 13. 安全模型

### 13.1 威胁与对策

| 威胁 | 对策 |
|---|---|
| 虚拟内网里的其他设备连上节点并执行操作 | mTLS + 证书链校验 + 按权限范围授权；EasyTier 网络密钥只是第一层防护 |
| 控制端设备丢失 | 证书吊销并同步；证书有有效期；根密钥离线保存 |
| 根密钥泄露 | 根密钥加密保存，支持硬件密钥（P2）；提供轮换根密钥、重新签发证书的流程 |
| 同一台机器上的其他用户冒充 host 或 hook | 本地 IPC 只允许当前用户访问（Unix socket 权限 0600，Windows 命名管道的访问控制只允许当前用户 SID）|
| 恶意输入注入导致破坏性操作 | 危险操作二次确认；审计；可以为只读设备签只有 `read` 权限的证书 |
| 推送内容泄露代码或敏感信息 | 推送内容默认只包含状态和实例名；附带摘要可选，并可以脱敏 |
| 入口替换被篡改，被用来劫持 harness | 入口替换目录只有当前用户可写；`shim doctor` 校验二进制哈希 |
| 名册回滚攻击 | 名册版本号单调递增，节点拒绝版本更低的名册 |

### 13.2 合规

- 账号切换必须人工确认，不提供无人值守的自动轮换来规避额度。
- 文档里明确：用户需要遵守各 harness 和模型厂商的服务条款。

---

## 14. 里程碑与验收

| 里程碑 | 周期（估算）| 内容 | 验收标准 |
|---|---|---|---|
| **M0 技术验证** | 1 周 | ① host 在 macOS / Linux / **Windows（PowerShell 和 CMD）** 上透明托管 Claude Code、Codex、Antigravity CLI；② 屏幕规则识别准确率摸底；③ 验证 dsh 本地 API 能否使用；④ EasyTier 在国内跨网络的打洞成功率 | 三个系统上直接运行与经入口替换运行肉眼无差异；输出一份验证报告 |
| **M1 单机闭环** | 2 周 | node、shim、host、hook；CLI 规则包；本机 TUI；本地 SQLite；通知（Bark / ntfy / 飞书）| 在一台机器上完成场景 S1、S2、S5 |
| **M2 多机去中心化（v0.1 发布）** | 2 周 | 根密钥、证书、名册同步；EasyTier 网络层；远程 TUI 和非交互命令；审计；doctor；安装脚本 | 3 台机器（mac、Windows、Linux）完成 S1、S2、S5、S6；**控制端关机重开或换机器后状态完整**；关闭控制端后仍能收到推送 |
| **M3 运维能力（v0.2）** | 3 周 | 账号 profile 与换号重启；交接；dsh 适配器；tmux 兼容；脱离终端继续运行；批量操作 | 完成 S3、S4 |
| **M4 GUI 只读与手机网页（v0.3）** | 3–4 周 | 三个系统的 GUI 辅助进程（只读）；GUI 规则包；节点提供的手机网页 | 三个系统上 GUI harness 的“等人工确认”识别率 ≥ 90%（以内置规则包为准）；手机上能完成 S2 |
| **M5 GUI 交互与桌面控制端（v0.4）** | 4 周 | GUI 交互；桌面 GUI 控制端；硬件红绿灯接口 | 完成 S7 |
| **M6（v0.5+）** | — | 远程启动 harness；结构化协议适配器；浏览器扩展 | — |

---

## 15. 竞品与差异

> 下表依据公开资料整理，能力细节需要在采用或对标前再核实一遍。

| 产品 | 多机 | 多家 harness | GUI | 接管已有实例 | 换号 / 交接 | 不需要中心服务器 | Windows |
|---|---|---|---|---|---|---|---|
| Happy（slopus/happy）| ✅ | ✅（Claude / Codex / Gemini）| ❌ | ❌（需包一层启动）| ❌ | ❌（依赖 relay，可自建）| 部分 |
| Paseo | ✅ | ✅ | ❌ | ❌ | ❌ | 需要 daemon 加客户端连接 | ? |
| p2pmux | ✅（P2P）| ✅ | ❌ | ❌ | ❌ | ✅ | ? |
| Drover | ✅ | ✅ | ❌ | ? | ❌ | ? | ? |
| Agent Deck / Claude Squad | ❌ | ✅ | ❌ | ❌（tmux）| ❌ | — | ❌ |
| VibeTunnel | 部分 | 任意 CLI | ❌ | ❌（`vt` 前缀）| ❌ | 需要配合组网 | 部分 |
| AionUi | ❌ | ✅ | 自身是 GUI | ❌ | ❌ | — | ✅ |
| cc-switch / CLIProxyAPI | ❌ | ✅ | — | — | 只能换号 | — | ✅ |
| 厂商官方远程控制 | ✅ | 只有自家 | 只有自家 | 只有自家 | ❌ | ❌ | — |
| **TenRein** | ✅ | ✅（规则包扩展）| ✅（v0.3 / v0.4）| ✅（入口替换无感接入 + dsh 等 API 接入）| ✅ | ✅（EasyTier）| ✅ |

可以借鉴或复用的部分：VibeTunnel 和 Happy 的入口包装思路、coder/agentapi 的终端输出解析、cc-switch 的 profile 思路、各家 hooks、EasyTier。

---

## 16. 风险与对策

| 风险 | 可能性 | 影响 | 对策 |
|---|---|---|---|
| Windows ConPTY 的兼容问题（按键编码、字符宽度、旧版 conhost）| 中 | 高 | M0 专项验证；建立 Windows 终端兼容测试矩阵；出问题时退回原样 |
| harness 升级后界面文本变化，屏幕规则失效 | 高 | 中 | 优先用 hooks 和 API；规则包带版本范围；社区维护；用 `adapter test` 做回归 |
| PATH 优先级让入口替换失效（尤其是 Windows 系统 PATH、PowerShell 别名）| 中 | 中 | `shim doctor`；安装时检测并给出修复方案；用 PowerShell profile 函数兜底 |
| EasyTier 公共节点不稳定或被限速 | 中 | 中 | 支持配置多个引导 peer；任意一个节点都可以兼做引导；网络层可插拔（Tailscale 或直连）|
| GUI 自动化受系统权限限制（macOS TCC、Windows UIPI、Wayland）| 高 | 中 | 先只读；做权限引导；明确列出能力边界 |
| dsh 没有稳定的本地 API | 中 | 低 | 改用插件主动推送；或者退化为把它当 GUI（浏览器页面）处理 |
| 账号切换涉及服务条款 | 低 | 中 | 只允许人工确认；在文档中提示 |
| 远程控制能力被滥用（安全）| 低 | 高 | 第 13 节的全部措施；默认只签最小权限 |

---

## 17. 待核实事项

| # | 事项 | 计划在哪个阶段解决 |
|---|---|---|
| Q1 | DeepSeek Harness 本地 HTTP / WebSocket 接口的细节（读 `deepseek-ai/deepseek-harness` 源码）| M0 |
| Q2 | Antigravity CLI 的 hooks 配置、多账号对应的配置目录或环境变量、恢复会话的参数 | M0 |
| Q3 | Gemini CLI 和 dsh 的多账号隔离方式 | M3 前 |
| Q4 | EasyTier 公共节点的可用性；EasyTier 是否有本地管理接口，方便托管它（FR-NET-07）| M0 / M3 |
| Q5 | Windows 下 npm 生成的 `.ps1` / `.cmd` 入口与入口替换 `.exe` 在 PowerShell 里的解析优先级 | M0 |
| Q6 | 名字 `tenrein` 在 GitHub、npm、Homebrew、Scoop 上是否可用 | 建仓前 |

---

## 附录 A：首批 Harness 支持矩阵

| Harness | 形态 | 接入等级 | 状态来源 | 操作 | 账号切换 | 版本 |
|---|---|---|---|---|---|---|
| Claude Code CLI | CLI | B（入口替换）| hooks + jsonl 日志 + 屏幕 | 写入 PTY | `CLAUDE_CONFIG_DIR` + `--resume` | v0.1 / v0.2 |
| Codex CLI | CLI | B | hooks + 会话日志 + 屏幕 | 写入 PTY | `CODEX_HOME` + `resume` | v0.1 / v0.2 |
| Antigravity CLI（`agy`）| CLI | B | hooks + 屏幕 | 写入 PTY | 待核实 | v0.1 |
| Gemini CLI | CLI | B | hooks + 屏幕 | 写入 PTY | 待核实 | v0.1 |
| 任意 CLI | CLI | B | 通用规则包 | 写入 PTY | — | v0.1 |
| DeepSeek Harness（`npx @deepseek-ai/dsh`）| 本地 Web | A（本地 API）| API / 插件 | API | 凭据文件 profile | v0.2 |
| 已有 tmux 会话 | CLI | B（兼容）| capture-pane | send-keys | — | v0.2 |
| Antigravity / Claude 桌面版 / ChatGPT 桌面版 / 其他 GUI | GUI | D | 无障碍树 + 截图（+ 可选视觉模型）| 无障碍接口或键鼠 | 提醒 | v0.3 只读 / v0.4 交互 |

## 附录 B：命名记录

- 最终名称：**TenRein（十驾）**，取自「驽马十驾，功在不舍」。
- 备选：`tenhitch`（套十次车，更贴近「十驾」本义）、`shijia`（拼音）。
- 已排除：`tackroom`（同名项目太多），以及 `reins`、`drover`、`muster`、`musher`、`teamster`、`auriga`（已被同领域或相近领域的项目占用）。
