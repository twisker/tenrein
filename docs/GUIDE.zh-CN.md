# TenRein（十驾）使用指南与教程

> **驽马十驾，功在不舍。** ——《荀子·劝学》
>
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

本文档介绍如何安装、配置和日常使用 TenRein（命令行短别名 `trn`）。当前覆盖 **M1 单机闭环**的全部功能；多机去中心化组网（M2）上线后会同步更新。

---

## 目录

1. [安装与构建](#1-安装与构建)
2. [5 分钟快速上手教程](#2-5-分钟快速上手教程)
3. [核心概念与接入等级](#3-核心概念与接入等级)
4. [入口替换（Shim）详解](#4-入口替换shim详解)
5. [Hooks 集成](#5-hooks-集成)
6. [TUI 控制台操作指南](#6-tui-控制台操作指南)
7. [命令行参考（CLI）](#7-命令行参考cli)
8. [通知推送配置](#8-通知推送配置)
9. [配置文件参考（config.toml）](#9-配置文件参考configtoml)
10. [自定义规则包（Adapter Rule Pack）](#10-自定义规则包adapter-rule-pack)
11. [开机自启与日志运维](#11-开机自启与日志运维)
12. [常见问题与排障](#12-常见问题与排障)

---

## 1. 安装与构建

目前需从源码构建，依赖 Go 1.26+（纯 Go，无需 C 编译器 / cgo）：

```sh
git clone https://github.com/twisker/tenrein.git
cd tenrein
make build
```

构建产物位于：
- `./bin/tenrein`
- `./bin/trn`（指向 `tenrein` 的短别名软链接，避开 Unix 自带的 `tr`）

建议将其复制到 PATH 中的目录，例如 `/usr/local/bin` 或 `~/.local/bin`：

```sh
mkdir -p ~/.local/bin
cp bin/tenrein ~/.local/bin/tenrein
ln -sf ~/.local/bin/tenrein ~/.local/bin/trn
```

验证安装：

```sh
trn version
```

---

## 2. 5 分钟快速上手教程

### 第一步：启动节点守护进程

你可以先在前台试跑：

```sh
tenrein node run
```

或者注册为登录自启服务（推荐，后台常驻且崩溃自动拉起）：

```sh
tenrein node install-service
```

- **macOS**：安装到 `~/Library/LaunchAgents/dev.tenrein.node.plist`
- **Linux**：安装到 `~/.config/systemd/user/tenrein-node.service`
- **Windows**：注册为当前用户的登录计划任务（`TenRein Node`）

### 第二步：安装入口替换（Shim）

把你日常使用的 CLI harness 交给 TenRein 托管，例如 Claude Code 和 Codex：

```sh
tenrein shim install claude codex
```

打开一个新的终端窗口（或重新 `source ~/.zshrc` / `~/.bashrc`），检查是否生效：

```sh
tenrein shim doctor
```

看到 `✓` 且 `resolves to` 指向 `~/.tenrein/bin/...`，即表示生效。

### 第三步（推荐）：安装 Hooks

屏幕规则能识别大部分状态，配合各工具原生的 Hooks 可以做到毫秒级、零误判的状态识别：

```sh
tenrein hook install claude
tenrein hook install codex
tenrein hook install gemini
```

> 安装前会自动将原配置备份到 `~/.tenrein/backups/`，随时可用 `tenrein hook uninstall <harness>` 完整还原。

### 第四步：照常启动你的 AI 工具

像平时一样，在任意项目目录里运行：

```sh
cd ~/work/my-project
claude
```

你不会感觉到任何使用习惯上的变化——终端透传、颜色、按键、窗口缩放、Ctrl-C 和退出码都与直接运行一致。如果某次是非交互管道调用（例如 `claude -p "..."`），TenRein 会自动直通放行，不创建 PTY。

### 第五步：打开控制台查看和操控

在另一个终端里打开交互式 TUI：

```sh
trn tui
```

或者用非交互命令（支持 `--json`，方便写脚本）：

```sh
trn ls                           # 列出所有实例（需要人工介入的排最前）
trn show claude@my-project       # 查看详情与当前屏幕内容
trn approve claude@my-project    # 批准当前等待确认的权限请求
trn send claude@my-project "先跑一下单测"   # 向实例发消息
trn attach claude@my-project     # 实时接入终端，按 Ctrl-] 退出接入
```

---

## 3. 核心概念与接入等级

### 状态与红绿灯

| 状态 | 标识 | 含义 | 默认推送通知 |
|---|---|---|---|
| `WAITING_APPROVAL` | 🟡 | 等待权限批准（执行命令、修改文件等）| 是 |
| `WAITING_INPUT` | 🟡 | 等待人工回答或确认方案 | 是 |
| `BLOCKED_QUOTA` | 🔴（闪烁）| 额度耗尽或触发限流 | 是 |
| `ERROR` | 🔴 | 发生错误 | 是 |
| `STALLED` | 🟠 | 长时间无输出（疑似卡住）| 可选 |
| `RUNNING` | 🟢 | 正在工作 | 否 |
| `IDLE_DONE` | 🔵 | 本轮完成，等待新任务 | 可选 |
| `STOPPED` | ⚫ | 进程已退出（异常退出码默认推送）| 仅异常时 |
| `UNKNOWN` | ⚪ | 信号不足 | 否 |
| `NODE_OFFLINE` | ⚪（虚线）| 所在节点离线 | 可选 |

### 信号融合优先级

同一实例可能同时有多种状态来源，TenRein 按以下优先级融合：

`hook`（最高） > `api` > `log` > `screen`（屏幕规则，带 800ms 去抖） > `process`

高优先级信号生效后有 2 秒保护窗口，避免滞后的屏幕帧把状态冲掉；窗口过后，屏幕变化仍能反映本地手动操作。

### 接入等级（`LVL` 列）

- **B（Host 托管）**：经由入口替换启动，支持查看屏幕、批准/拒绝、发消息、中断、实时接入终端。
- **C（仅 Hooks / 只读）**：未走入口替换但触发了 hooks 的历史或管道实例，支持查看状态与摘要，不支持输入操作。

---

## 4. 入口替换（Shim）详解

入口替换会在 `~/.tenrein/bin/`（Windows 为 `%APPDATA%\tenrein\bin\`）下创建指向 `tenrein` 的同名入口，并将该目录前置到 `PATH`。

```sh
tenrein shim install claude codex agy gemini   # 安装
tenrein shim list                              # 查看已安装列表
tenrein shim doctor                            # 诊断 PATH 顺序与哈希校验
tenrein shim uninstall codex                   # 卸载单个
tenrein shim uninstall                         # 卸载全部并自动还原 PATH
```

### 安全与兜底机制

- **防死循环**：通过环境变量 `TENREIN_SHIM_ACTIVE` 和 `TENREIN_SHIM_USED` 防止真实程序内部的包装脚本再次命中 shim。
- **一键临时禁用**：设置 `TENREIN_DISABLE=1` 运行命令，直接透传执行真实程序：
  ```sh
  TENREIN_DISABLE=1 claude
  ```
- **出错不碍事**：PTY 初始化或本地 socket 失败时，自动退回直接 `exec` 真实程序，仅在 `~/.tenrein/logs/host.log` 记录警告。
- **Windows 特别说明**：Windows 搜索顺序是“系统 PATH 优先于用户 PATH”。若真实程序装在系统 PATH 下，`shim install` 会自动在 PowerShell Profile 中注入函数兜底，并提示 CMD 下的处理方式。

---

## 5. Hooks 集成

| Harness | 修改的配置文件 | 安装命令 | 卸载命令 |
|---|---|---|---|
| Claude Code | `$CLAUDE_CONFIG_DIR/settings.json`（默认 `~/.claude/settings.json`）| `tenrein hook install claude` | `tenrein hook uninstall claude` |
| Codex CLI | `$CODEX_HOME/config.toml`（默认 `~/.codex/config.toml`）| `tenrein hook install codex` | `tenrein hook uninstall codex` |
| Gemini CLI | `~/.gemini/settings.json` | `tenrein hook install gemini` | `tenrein hook uninstall gemini` |

注意事项：
- 如果 Codex 的 `config.toml` 里原本已经手动配置了其他 `notify`，TenRein 会拒绝覆盖并提示你手动串联。
- `tenrein hook --harness <h>` 由 harness 自动调用，不会向 stdout 输出任何内容，也不会以非零退出码打断 harness。

---

## 6. TUI 控制台操作指南

运行 `tenrein tui`（或 `trn tui`）。界面语言自动跟随系统环境，也可以显式指定：

```sh
trn tui --lang zh
trn tui --lang en
```

### 界面布局

- **左侧**：按节点 / 项目 / harness 分组的实例树，默认把 **需要人工处理（黄灯/红灯）** 的实例排在最上方。
- **右侧**：当前选中实例的详细状态、来源、目录与 Git 分支、最新摘要以及实时屏幕快照。
- **底部**：快捷键提示、输入框或操作反馈。

### 快捷键一览

| 按键 | 功能 | 说明 |
|---|---|---|
| `↑` / `k`、`↓` / `j` | 切换选中实例 | — |
| `a` | 批准（Approve）| 携带当前状态版本号，防止并发重复批准 |
| `d` | 拒绝（Deny）| 同上 |
| `i` | 输入消息 | 底部弹出输入框，`Enter` 发送，`Esc` 取消 |
| `c` | 继续（Continue）| 发送规则包定义的“继续”指令 |
| `x` | 中断（Interrupt）| 危险操作，需要按 `y` 二次确认 |
| `t` / `Enter` | 实时接入终端 | 全屏接管 PTY，按 **`Ctrl-]`** 退出接入并返回 TUI |
| `/` | 过滤 | 按名称、状态或 ID 实时过滤 |
| `v` | 切换视图 | 循环切换：全部（按节点）→ 只看需要我的 → 按项目 → 按 harness |
| `?` | 显示帮助 | 在底部状态栏展示完整快捷键 |
| `q` / `Ctrl-C` | 退出 TUI | 退出控制端不会影响任何正在运行的 harness |

> 快捷键 `s`（换号）和 `h`（交接）将在 v0.2 版本开放。

---

## 7. 命令行参考（CLI）

所有查询与操作命令均支持全局 `--json` 参数，便于与 `jq` 或自动化脚本结合。

### 实例 ID 模糊匹配

所有 `<id>` 参数支持以下任意写法：
- 完整 ID 或唯一前缀：`a1b2c3d4` 或 `a1b2`
- 完整展示名：`mac/codex@proj-x`
- 简写：`codex@proj-x` 或 `proj-x`

当匹配到多个实例但只有一个处于运行中时，自动命中运行中的那个；否则报错并列出候选项。

### 常用命令

```sh
# 列出所有实例
trn ls [--json]

# 查看详情与当前屏幕，-n 同时附带最近 N 行滚动缓冲
trn show <id> [-n 50] [--json]

# 向实例发送文本（默认附带回车；--no-submit 只打字不回车）
trn send <id> "请修复刚才的测试失败" [--no-submit] [--force]

# 批准 / 拒绝待确认请求（--rev 用于并发乐观锁）
trn approve <id> [--rev <n>] [--force]
trn deny <id> [--rev <n>] [--force]

# 发送继续指令
trn continue <id> [--force]

# 中断实例（默认提示确认，脚本中加 -y）
trn interrupt <id> [-y]

# 实时接入终端（--read-only 只看不可写；按 Ctrl-] 退出）
trn attach <id> [--read-only]

# 实时监听所有状态变化流
trn watch [--json]

# 查看某个实例的状态变更历史（默认保留 7 天）
trn history <id> [-n 50] [--json]

# 查看节点只追加审计日志
trn audit [-n 50] [--json]

# 全方位体检
trn doctor [--json]

# 查看节点或托管进程日志
trn logs [-f] [--which node|host]
```

**退出码约定**：
- `0`：成功
- `1`：一般错误（参数错误、未找到、拒绝等）
- `2`：本地节点守护进程未运行
- `3`：待审批项已被其他控制端处理（`already handled`）

---

## 8. 通知推送配置

通知由 **节点守护进程直接发出**，即使关闭了 TUI 或控制端离线，仍会准时推送。

### 添加渠道

```sh
# Bark (iOS)
trn notify add bark --name iphone --url "https://api.day.app/<YOUR_KEY>"

# ntfy
trn notify add ntfy --name phone --url "https://ntfy.sh/<YOUR_TOPIC>" [--token "<TOKEN>"]

# 飞书自定义机器人（支持签名校验）
trn notify add feishu --name work --url "https://open.feishu.cn/open-apis/bot/v2/hook/<ID>" --secret "<SECRET>"

# 企业微信机器人
trn notify add wecom --name corp --url "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<KEY>"

# Telegram Bot
trn notify add telegram --name tg --token "<BOT_TOKEN>" --chat-id "<CHAT_ID>"

# 通用 Webhook（POST JSON）
trn notify add webhook --name custom --url "https://example.com/hook" [--token "<BEARER>"]
```

### 管理与测试

```sh
trn notify list              # 查看已配置渠道与触发策略
trn notify remove <name>     # 移除渠道
trn notify test              # 通过运行中的节点发送测试推送
```

> 修改渠道配置后，请重启 `tenrein node` 使其生效。

---

## 9. 配置文件参考（config.toml）

配置文件位置：
- macOS / Linux：`~/.tenrein/config.toml`
- Windows：`%APPDATA%\tenrein\config.toml`
- 环境变量 `TENREIN_HOME` 可覆盖根目录（适合开发或测试隔离）。

完整配置示例：

```toml
[node]
name = "macbook"          # 节点展示名，默认取主机名
stall_minutes = 10        # 卡住检测阈值（分钟）
history_days = 7          # SQLite 状态历史保留天数

[host]
scrollback = 5000         # 虚拟终端滚动缓冲行数
busy_policy = "queue"     # 本地 500ms 内正在打字时远程输入的策略：queue（排队）| reject（拒绝）

[notify]
on = ["WAITING_APPROVAL", "WAITING_INPUT", "BLOCKED_QUOTA", "ERROR", "STOPPED"]
throttle_minutes = 5      # 同一实例同一状态 N 分钟内最多推一次
quiet_hours = "23:00-08:00"  # 免打扰时段（支持跨午夜），留空关闭
include_summary = false   # 推送正文是否附带屏幕摘要（默认关闭以防泄露敏感代码）
muted = []                # 静音的实例 ID 列表

[[notify.channels]]
name = "iphone"
type = "bark"
url = "https://api.day.app/your-key"

[ui]
lang = "auto"             # auto | zh | en
```

---

## 10. 自定义规则包（Adapter Rule Pack）

TenRein 内置了 `claude`、`codex`、`gemini`、`agy` 和 `generic` 规则包。你可以在 `~/.tenrein/adapters/` 下放置 `.yaml` 文件来新增 harness 或覆盖内置规则。

```sh
trn adapter list                              # 列出所有已加载规则包
trn adapter test claude sample_screen.txt     # 用样例屏幕文本调试匹配结果
cat screen.txt | trn adapter test codex -     # 从标准输入测试
trn adapter reload                            # 热重载运行中节点的规则包
```

规则包示例（`~/.tenrein/adapters/mytool.yaml`）：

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
    tail: 20                 # 仅检查最后 20 行非空内容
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

## 11. 开机自启与日志运维

```sh
# 注册 / 卸载开机自启服务
trn node install-service
trn node uninstall-service

# 查看滚动日志
trn logs -f                  # 节点日志 (~/.tenrein/logs/node.log)
trn logs --which host -f     # 托管进程日志 (~/.tenrein/logs/host.log)
```

数据目录 `~/.tenrein/` 结构：
- `config.toml`：用户配置
- `adapters/`：用户自定义规则包
- `bin/`：shim 入口目录
- `run/node.sock` & `run/h/*.sock`：本地通信 socket（仅当前用户可读写）
- `state.db`：SQLite 状态历史与实例快照
- `audit.jsonl`：只追加审计日志
- `backups/`：安装 hooks 前的原始配置文件备份
- `logs/`：运行日志

---

## 12. 常见问题与排障

**Q1：`trn ls` 提示 `node is not running`**
说明节点守护进程还没启动。执行 `trn node run`（前台）或 `trn node install-service`（后台自启）。

**Q2：装完 shim 后启动 `claude`，`trn ls` 里看不到实例**
运行 `tenrein shim doctor` 检查：
- 若提示 PATH 命中了真实程序而非 shim，请重开终端或确认 `~/.tenrein/bin` 排在 nvm / volta / Homebrew 目录之前。
- 若是用管道或非交互脚本启动的（如 `claude -p ...`），shim 会按设计直接放行，只通过 hooks 登记为只读实例。

**Q3：远程 `approve` 报 `local user is typing`**
为了避免远程按键和你本机键盘撞车，本地 500ms 内有按键时远程输入默认排队最多 5 秒（或被拒绝）。如需强行发送，加 `--force`。

**Q4：实时接入终端后怎么退出？**
按 **`Ctrl-]`**（同时按 Control 和右中括号 `]`），即可安全脱离接入并恢复原终端界面，harness 继续在后台运行。

**Q5：怎么彻底关闭 TenRein 的接入？**
```sh
tenrein shim uninstall
tenrein hook uninstall claude   # 对安装过的每个 harness 执行
tenrein node uninstall-service
```
