---
name: tenrein-mesh
description: 控制、配置与排障 TenRein（十驾）的去中心化组网（EasyTier 虚拟内网或纯局域网/已有 VPN 模式）。自动完成 EasyTier 下载安装、easytier.toml 与 config.toml 联动生成、后台系统服务注册、自建中继切换与 P2P/中继连通性诊断，最大程度减少用户输入。
---

# TenRein 去中心化组网控制 Skill

当用户要求**组建多机虚拟内网、让新机器加入 EasyTier 网络、更换自建中继节点、切换到纯局域网/已有 VPN 模式、把 EasyTier 设为开机常驻，或排查 `NODE_OFFLINE` 连通性问题**时，使用本 Skill。

> 联动 Skill：
> - 安装 TenRein 本体：`skills/install-tenrein/SKILL.zh-CN.md`
> - 连接主控制器、节点配对与证书吊销：`skills/tenrein-connect/SKILL.zh-CN.md`

## 核心原则

1. **绝不问可推断或有缺省的参数**：自动探测系统架构、主机名与 EasyTier 安装状态；默认采用 `dhcp = true`、`port = 7433`、`subnet = "10.144.144.0/24"`、公共引导节点 `tcp://public.easytier.cn:11010`。
2. **只问必要信息**：
   - **新建网络**：**0 问题**，自动生成随机网络名与 32 位高强度密钥。
   - **加入已有网络**：仅询问 `network_name` 与 `network_secret`（可在已有机器运行 `tenrein net join-cmd` 直接获取）。
   - **纯局域网/已有 VPN 模式**：自动探测本机内网 IP 并写入配置。
3. **安全底线**：绝不将 `0.0.0.0` 或公网 IP 写入 `listen_addrs`，只允许绑定 EasyTier 虚拟网卡、私网 IP 和 `127.0.0.1`。

---

## 流程 1：创建新的 EasyTier 虚拟内网（第一台机器）

1. 一键安装 EasyTier（已安装时自动跳过）：
   ```sh
   tenrein net install-easytier --json
   ```
2. 自动生成随机凭证、`~/.tenrein/easytier.toml` 并同步到 `config.toml`：
   ```sh
   tenrein net init --json
   ```
   *（若用户指定了自建中继节点，追加 `--peer tcp://relay.example.com:11010`。）*
3. 注册并启动 EasyTier 后台系统服务：
   ```sh
   tenrein net install-service
   ```
   - macOS / Linux 非 root 时会生成 plist/unit 并给出单行 `sudo` 激活命令，请执行该命令（或请用户确认该次提权）；
   - Windows 请在管理员 PowerShell 中执行。
4. 检查入网状态与虚拟 IP：
   ```sh
   tenrein net status --json
   ```
5. 输出其他机器的一行加入命令给用户：
   ```sh
   tenrein net join-cmd
   ```

---

## 流程 2：加入已有 EasyTier 网络（新增节点或新控制端）

1. 一键安装 EasyTier：
   ```sh
   tenrein net install-easytier --json
   ```
2. 用已有网络名与密钥写入配置：
   ```sh
   tenrein net init --name "<NETWORK_NAME>" --secret "<NETWORK_SECRET>" [--peer "<CUSTOM_PEER>"] --json
   ```
3. 注册并启动 EasyTier 后台服务：
   ```sh
   tenrein net install-service
   ```
4. 等待 3–5 秒检查连通性：
   ```sh
   tenrein net status --json
   ```
   确认 `online: true`、已分配 `virtual_ip`，且能看到其他机器（`p2p` 或 `relay`）。
5. **下一步**：自动衔接 `skills/tenrein-connect/SKILL.zh-CN.md` 完成与主控制器的配对认证！

---

## 流程 3：切换为纯局域网 / 已有 VPN 模式（不装 EasyTier）

适用于所有机器已在同一局域网、Tailscale、WireGuard 或公司内网的场景：

1. 自动探测本机内网 IP（如 `192.168.1.10` 或 `100.x.y.z`）。
2. 修改配置：
   ```sh
   tenrein config set network.provider manual
   ```
   并在 `~/.tenrein/config.toml` 的 `[network]` 段写入 `listen_addrs = ["<内网IP>"]`（控制端可额外填 `remote_nodes = ["<节点IP>:7433"]`）。
3. 重启 `tenrein node` 并运行 `tenrein doctor --json` 验证。

---

## 流程 4：排查 `NODE_OFFLINE` 与高延迟

1. 运行 `tenrein net status --json` 与 `tenrein doctor --json`。
2. 依次检查：
   - EasyTier 是否在线，如离线查看 `~/.tenrein/logs/easytier.log`；
   - 若公共中继延迟过高，追加额外 `--peer` 或指定一台有公网/内网可达的节点作为引导 peer；
   - 确认 `tenrein node` 是在 EasyTier 上线后启动/重启的（以便监听 `7433` 端口绑定虚拟网卡 IP）；
   - 检查本机防火墙是否放行虚拟网卡上的 `7433/tcp`。
