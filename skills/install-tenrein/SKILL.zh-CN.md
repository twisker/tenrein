---
name: install-tenrein
description: 供 AI 编程工具（Claude Code、Codex、Antigravity、Gemini CLI 等）一键傻瓜式自动安装与配置 TenRein（十驾）的标准 Skill。自动探测系统环境、已安装的 harness、桌面 GUI 应用与第三方依赖（EasyTier、tenrein-gui-helper），采用合理缺省值零废话完成安装与配置，并通过 `tenrein doctor` 自动体检验证。
---

# 一键安装与配置 TenRein（十驾）Skill

当用户让你在本机安装、初始化或接入 **TenRein（短别名 `trn`）** 时，请严格按照本 Skill 执行。

> TenRein 完整 Skill 套件：
> - **一键安装与单机自动初始化**（本 Skill）：`skills/install-tenrein/SKILL.zh-CN.md`
> - **去中心化组网控制（EasyTier / 自建中继 / 纯局域网）**：`skills/tenrein-mesh/SKILL.zh-CN.md`
> - **主控制器连接、节点配对、换电脑与证书吊销**：`skills/tenrein-connect/SKILL.zh-CN.md`

## 核心交互原则（必须遵守）

1. **绝不问可推断或有合理缺省的问题**：不要向用户询问主机名、语言、端口、滚动缓冲、卡住超时、已安装哪些 harness、EasyTier 网段或默认网络名/密钥等——全部由程序自动探测并采用合理缺省值。
2. **仅询问绝对必要的信息**：
   - **单机使用**：**0 问题**，直接安装并执行 `tenrein setup --yes`。
   - **多机使用**：仅在用户未说明时确认一件事——本机是**第一台主控机**还是**加入已有集群的节点**；若是加入节点，仅询问 `net-name` 与 `net-secret`。
   - **通知推送**（仅当用户主动提及时）：仅询问推送渠道与 URL/Key。
3. **自动安装并配置第三方依赖**：
   - 安装 `tenrein` 时顺带安装 `tenrein-gui-helper`（预编译下载或本机 `swiftc`/`go` 自动编译）。
   - 多机模式下自动调用 `tenrein net install-easytier` 下载 EasyTier，并自动生成 `easytier.toml` 与 `config.toml` 的联动配置，无需用户手工编辑配置文件。
4. **交付后告知修改入口**：汇报自动采用的缺省值，并告知随时可通过 `tenrein config set <key> <value>` 或 `tenrein config edit` 修改任何配置。

---

## 第一步：静默探测本机环境

不要打扰用户，直接执行一行探测命令：

- **macOS / Linux**：
  ```sh
  uname -sm; command -v tenrein go git swiftc easytier-core easytier-cli tmux claude codex gemini agy || true
  ```
- **Windows PowerShell**：
  ```powershell
  [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture; foreach ($c in 'tenrein','go','git','dotnet','easytier-core','claude','codex','gemini','agy') { if (Get-Command $c -ErrorAction SilentlyContinue) { $c } }
  ```

如果本机已安装 `tenrein`，可执行 `tenrein setup --detect --json` 获取完整探测结果。

---

## 第二步：自动安装 `tenrein`、`trn` 与 `tenrein-gui-helper`

若尚未安装 `tenrein`（或用户要求升级）：

- **macOS / Linux**：
  ```sh
  curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh -s -- --no-setup
  ```
  *（脚本优先下载预编译包与 `tenrein-gui-helper`；若尚未发布 Release 且本机有 Go，会自动克隆源码并用 Go / `swiftc` 编译。）*

- **Windows（PowerShell）**：
  ```powershell
  $env:TENREIN_NO_SETUP="1"; irm https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.ps1 | iex
  ```

---

## 第三步：一键自动初始化（`tenrein setup --yes`）

### 场景 A：单机默认安装（用户直接说“帮我装 TenRein”）

```sh
tenrein setup --yes --json
```

会自动完成：
- 按主机名与系统语言生成 `~/.tenrein/config.toml`；
- 为探测到的所有 CLI harness（`claude`、`codex`、`gemini`、`agy`）安装入口替换（shim）并前置 PATH；
- 自动备份原配置并为 `claude`/`codex`/`gemini` 写入 Hooks；
- 注册并启动系统登录自启守护进程（macOS launchd / Linux systemd --user / Windows 登录计划任务）。

### 场景 B：多机模式 —— 第一台主控电脑

```sh
tenrein setup --yes --controller --json
```

除场景 A 全部步骤外，还会自动：
- 一键下载安装 EasyTier（`easytier-core` 与 `easytier-cli`）到 `~/.tenrein/tools/`；
- 生成随机 EasyTier 网络名与密钥，写入 `~/.tenrein/easytier.toml` 并自动同步进 `config.toml`；
- 初始化 Ed25519 根密钥、初始签名名册 v1 与本机 `admin` 控制端证书。

完成后提醒用户：
1. 备份根密钥：`tenrein key export -o ~/tenrein-root-backup.json`；
2. 启动 EasyTier：`sudo ~/.tenrein/tools/easytier-core -c ~/.tenrein/easytier.toml`；
3. 在其他机器直接运行输出中给出的一行加入命令。

### 场景 C：多机模式 —— 加入已有集群的节点

仅当用户未提供时询问 `net-name` 与 `net-secret`，然后执行：

```sh
tenrein setup --yes --mesh --net-name "<NET_NAME>" --net-secret "<NET_SECRET>" --json
```

启动 EasyTier 后运行 `tenrein node join`，把生成的配对码交给主控执行 `tenrein node approve TRN1-...`。

---

## 第四步：自动体检与简明汇报

执行：

```sh
tenrein doctor --json
```

根据 JSON 结果向用户简明汇报：
1. **已自动装好并配置的项目**（shim、hooks、后台服务、GUI 辅助进程、EasyTier）；
2. **仅需人工点一下的系统权限**（如 macOS 下若 `gui helper` 提示缺少辅助功能/录屏权限，给出系统设置路径；并提示重开终端让新 PATH 生效）；
3. **立即开始使用**：`trn tui`（终端控制台）、`trn desktop`（桌面双栏窗口）、`trn web`（手机扫码控制台）；
4. **后续随时调整缺省值**：
   ```sh
   tenrein config show
   tenrein config set node.name <新名字>
   tenrein config set host.detach_on_hup true
   tenrein notify add bark --name iphone --url "https://api.day.app/<KEY>"
   ```
