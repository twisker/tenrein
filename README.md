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

- [中文使用指南与教程](docs/GUIDE.zh-CN.md)
- [English User Guide & Tutorial](docs/GUIDE.en.md)
- [产品需求文档 PRD](design/TenRein-PRD.md)
- [开发说明 Development Notes](docs/DEVELOPMENT.md)

## Status / 进度

> [!NOTE]
> **v0.3（M1 单机闭环 + M2 多机去中心化 + M3 运维能力 + M4 GUI 只读接入与手机网页控制端）主体功能已完成**，全量单元测试、端到端测试与三平台编译均已通过。

| 里程碑 | 内容 | 状态 |
|---|---|---|
| M1 单机闭环 | node、shim、host、hook；CLI 规则包；本机 TUI；SQLite；通知；卡住检测 | ✅ 已完成 |
| M2 多机去中心化（v0.1）| Ed25519 根密钥、X.509 设备/节点证书与吊销、防回滚签名名册、EasyTier 网络层、mTLS、多节点 TUI/CLI、安装与卸载脚本 | ✅ 已完成 |
| M3 运维能力（v0.2）| 账号 profile 与原地换号重启、跨 harness 交接包、DeepSeek Harness 本地 API、tmux 兼容、脱离终端运行、批量操作与 TUI 联动 | ✅ 已完成 |
| M4 GUI 只读与手机网页（v0.3）| macOS Swift / Windows C# / Linux Go 原生 GUI 辅助进程、4 个内置 GUI 规则包、按需截图与可选视觉模型兜底、内置中英文手机网页控制端 | ✅ 已完成 |
| M5 GUI 交互与桌面控制端（v0.4）| GUI 点击/输入交互、桌面 GUI 控制端、硬件红绿灯接口 | ⏳ 下一步 |

## Build / 构建

需要 Go 1.25+，不依赖 cgo：

```sh
make build        # 生成 bin/tenrein 和短别名 bin/trn
make test
make cross        # 交叉编译所有支持的平台
make run-node     # 用独立的 .tenrein-dev 目录运行节点，不影响 ~/.tenrein
```

## Quick start (M1, single machine) / 快速开始

```sh
tenrein node run &                 # 启动节点守护进程
tenrein shim install claude codex  # 安装入口替换，之后照常输入 claude / codex
tenrein hook install claude        # 可选：写入 hooks，状态识别更准确
tenrein tui                        # 打开控制台
tenrein ls --json                  # 或者用非交互命令
```

## License

[MIT](LICENSE)
