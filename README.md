# TenRein（十驾）

> **驽马十驾，功在不舍。** ——《荀子·劝学》
>
> *My horses may be slow, but I hold ten reins — success lies in perseverance.*

**TenRein** comes from the line above. *Ten* stands for 「十」 and *Rein* for 「驾」: one person holds the reins and drives many AI harnesses at once. The original line says a slow horse that keeps going for ten days covers the same ground as a fast one. Each agent can be slow. What gets the work done is that you never let go of the reins.

TenRein（十驾）的名字取自上面这句。Ten 对应「十」，Rein（缰绳）对应「驾」，意思是一人执缰，同时驾驭多个 AI harness。

---

## What is TenRein / 这是什么

TenRein 是一个**去中心化、跨平台的 AI Harness 控制台**。在一个命令行界面里，你可以查看并操控分布在多台机器上、已经在运行的 AI 编程工具（Claude Code、Codex、Antigravity、Gemini CLI、DeepSeek Harness……）：看状态、回复、批准、中断、换账号、换一个 harness 接着干。**不需要远程桌面，也不需要中心服务器。**

- **接入无感**：通过入口替换（shim）把 `claude`、`codex` 等命令透明地放进托管 PTY，不改变你的使用习惯。
- **出错时不碍事**：TenRein 任何组件出故障，harness 都照常运行。
- **去中心化**：基于 EasyTier 组网，状态存在各节点上，控制端随时可以关机或换机器。
- **默认安全**：mTLS、按权限范围授权、危险操作二次确认、全程审计，凭据不离开本机。
- **三大系统都是一等公民**：macOS、Linux、Windows（PowerShell / CMD）。

## Documentation / 文档

- [中文使用指南与教程（v0.4）](docs/GUIDE.zh-CN.md)
- [English User Guide & Tutorial (v0.4)](docs/GUIDE.en.md)
- AI Harness Agent Skills（中英双语）：
  - **⭐ 全流程统一技能（推荐，内置于二进制 `tenrein skill install`）**：[tenrein/SKILL.md](skills/tenrein/SKILL.md) / [中文](skills/tenrein/SKILL.zh-CN.md)
  - 独立专项技能：[一键安装](skills/install-tenrein/SKILL.md) · [组网控制](skills/tenrein-mesh/SKILL.md) · [主控连接](skills/tenrein-connect/SKILL.md)
- [产品需求文档 PRD](design/TenRein-PRD.md)
- [开发说明 Development Notes](docs/DEVELOPMENT.md)

## Status / 进度

> [!NOTE]
> **v0.5（M1–M6 全部里程碑）均已完成**，全量单元测试、端到端测试、三平台编译与多平台 Release 流水线全部就绪。

| 里程碑 | 内容 | 状态 |
|---|---|---|
| M1 单机闭环 | node、shim、host、hook；CLI 规则包；本机 TUI；SQLite；通知；卡住检测 | ✅ 已完成 |
| M2 多机去中心化（v0.1）| Ed25519 根密钥、X.509 设备/节点证书与吊销、防回滚签名名册、EasyTier 网络层、mTLS、多节点 TUI/CLI、安装与卸载脚本 | ✅ 已完成 |
| M3 运维能力（v0.2）| 账号 profile 与原地换号重启、跨 harness 交接包、DeepSeek Harness 本地 API、tmux 兼容、脱离终端运行、批量操作与 TUI 联动 | ✅ 已完成 |
| M4 GUI 只读与手机网页（v0.3）| macOS Swift / Windows C# / Linux Go 原生 GUI 辅助进程、4 个内置 GUI 规则包、按需截图与可选视觉模型兜底、内置中英文手机网页控制端 | ✅ 已完成 |
| M5 GUI 交互、桌面托盘、手机小组件与一键自安装（v0.4）| GUI 交互点击/输入（S7）、轻拟物工匠风格桌面双栏控制端与系统托盘（`tenrein desktop --tray-only`，立体红绿灯+名称）、手机纯红绿灯小组件（`/widget` PWA + iOS Scriptable + Android JSON 深链直达）、硬件红绿灯（WS / MQTT）、`tenrein setup` / `node invite` / `whoami` / 统一 AI Harness Skill | ✅ 已完成 |
| M6 远程启动、结构化协议与浏览器扩展（v0.5）| 远程跨机启动新 Harness（`tenrein launch` / Web 新建会话，G10）、结构化协议适配器（ACP / Claude stream-json / Codex JSONL，`--protocol`，FR-ADP-08）、Manifest V3 浏览器扩展与本机桥接（ChatGPT / Claude / Gemini / DeepSeek 网页版接入，FR-GUI-08）、全平台 Release 矩阵打包 | ✅ 已完成 |

## Build / 构建

需要 Go 1.25+，不依赖 cgo：

```sh
make build        # 生成 bin/tenrein 和短别名 bin/trn
make test
make cross        # 交叉编译所有支持的平台
make run-node     # 用独立的 .tenrein-dev 目录运行节点，不影响 ~/.tenrein
```

## Quick start / 一键开始

**一行全自动安装（自动探测已装 harness，配置 shim、hooks、后台服务与合理缺省值）：**

```sh
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
```

```powershell
# Windows PowerShell
irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
```

**或直接让你的 AI Harness（Claude Code / Codex / Antigravity / Gemini CLI）加载统一技能 [skills/tenrein/SKILL.md](skills/tenrein/SKILL.md)（或 [中文版](skills/tenrein/SKILL.zh-CN.md)）完成全流程：**

1. **安装**：告诉你的 harness 通过 `tenrein` 技能一键安装 TenRein（`setup --yes` 顺带把该技能安装到本机所有 harness）。
2. **主控组网**：在主控机器上告诉 harness「开启 TenRein 并组网」→ 自动运行 `tenrein setup --yes --controller`，成为唯一主控实例并提醒备份根密钥与组网凭证。
3. **一行拉远程入网**：在主控上让 harness 生成一行远程指令（`tenrein node invite`）→ 粘贴给远端机器的 harness → 自动安装并执行 `tenrein node redeem TRNINV1-...`，一步连入主控网格受控。
4. **自我感知**：任意 harness 运行 `tenrein whoami --json` 即可感知自己是否正被 TenRein 托管控制、以及本机是主控制器（`controller`）还是远程节点（`remote_node`）。

安装完成后即可使用任意一种控制端：

```sh
trn whoami     # 自我感知：是否受控 + 主控/远程角色
trn tui        # 终端交互控制台
trn desktop    # 桌面双栏独立窗口
trn web        # 手机扫码网页控制台
trn ls --json  # 脚本/非交互命令
```

## License

[MIT](LICENSE)
