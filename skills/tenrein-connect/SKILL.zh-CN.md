---
name: tenrein-connect
description: 控制 TenRein（十驾）主控制器的初始化、节点配对入网、新增无状态控制端（新电脑/手机）、按最小权限签发设备证书、吊销丢失证书与移除节点。自动处理在线配对与离线兜底配对，并自动重启节点激活 mTLS 双向认证。
---

# TenRein 主控制器连接与信任管理 Skill

当用户要求**把本机连上主控制器、初始化主控机、批准节点加入、给新笔记本或手机授权控制、限制设备权限、吊销丢失设备证书或移除退役节点**时，使用本 Skill。

> 联动 Skill：
> - **全流程统一技能（推荐）**：`skills/tenrein/SKILL.zh-CN.md`
> - 安装 TenRein：`skills/install-tenrein/SKILL.zh-CN.md`
> - 配置 EasyTier 虚拟内网或局域网：`skills/tenrein-mesh/SKILL.zh-CN.md`

## 核心原则

1. **先探测再动手**：先执行 `tenrein whoami --json`（及 `tenrein doctor --json`）确认当前 harness 是否受控、本机角色是 `controller` / `remote_node` / `standalone`，跳过已完成步骤。
2. **只问绝对必要的信息**：
   - **根密钥口令**：初始化主控时询问是否设置保护口令（若用户希望完全免交互，才使用 `--no-passphrase`）。
   - **配对码（`TRN1-...`）**：批准远端节点时，仅向用户索要该节点生成的配对码（或若本机可通过 SSH 直连，可自动读取）。
   - **设备权限**：主控本机默认 `admin`；副设备默认 `read,input,approve`（90 天有效期），除非用户特别指定只读或限制节点。
3. **安全底线**：绝不把 `root.key.json` 复制到普通工作节点，绝不跨机器同步任何 harness 账号凭据（`~/.tenrein/profiles/`）。

---

## 流程 1：初始化主控制器（信任根）

1. 确认网络就绪（`tenrein net status --json`；如未组网，先执行 `skills/tenrein-mesh/SKILL.zh-CN.md`）。
2. 初始化 Ed25519 根密钥、初始签名名册 v1 与本机 `admin` 证书：
   ```sh
   tenrein key init
   ```
3. 立即导出根密钥离线备份并告知备份路径：
   ```sh
   tenrein key export -o ~/tenrein-root-backup.json
   ```
4. 若主控电脑本机也跑 harness，确认已启动 `tenrein node install-service`——`trn tui` / `trn desktop` / `trn ls` 会自动聚合本机与全部远端节点。

---

## 流程 2：将工作节点连接到主控制器

### 推荐方式（一行指令一步入网，无需来回拷贝）：
1. **在主控制器上生成一行邀请**：
   ```sh
   tenrein node invite --name <远程机器名> --json
   ```
   将输出的 `harness_prompt`（或 `tenrein node redeem TRNINV1-...` 命令）直接发给远程机器或远程 AI Harness。
2. **在远程机器 / 远程 Harness 上执行**：
   ```sh
   tenrein node redeem "TRNINV1-..." --json
   ```
   自动完成证书落地、签名名册同步、EasyTier 安装与后台服务、shim/hook/技能安装以及 mTLS 守护进程启动。执行 `tenrein whoami --json` 验证 `machine_role` 为 `remote_node`。

### 备选方式（两步交互配对）：
#### 在工作节点上：
1. 确认已加入同一 EasyTier 网络或局域网（`tenrein net status --json`；否则先执行 `skills/tenrein-mesh/SKILL.zh-CN.md`）。
2. 发起配对（节点名默认取主机名，无需询问）：
   ```sh
   tenrein node join
   ```
3. 将终端打印的 `tenrein node approve TRN1-...`（或二维码）交给用户在主控制器上执行。
4. 在线批准成功后，`node join` 会自动写入证书与名册并退出。
   - **离线配对兜底**：若主控当时连不上 `7434` 端口并输出了 `TRNACK1-...`，在工作节点执行：
     ```sh
     tenrein node join --complete "TRNACK1-..."
     ```
5. **重启节点守护进程**以立即启用 `7433` 端口的 mTLS 监听：
   ```sh
   tenrein node install-service
   ```
6. 执行 `tenrein doctor --json`，确认 `pki`（`+ node cert`）与 `roster` 均为 `ok`。

### 在主控制器上：
1. 批准节点配对码：
   ```sh
   tenrein node approve "TRN1-..."
   ```
2. 验证该节点已通过 mTLS 在线：
   ```sh
   tenrein node list --json
   tenrein ls
   ```

---

## 流程 3：新增副控制端 / 出差换新电脑（场景 S6）

控制端完全无状态，只需一张设备证书和根公钥证书：

1. **在持有根密钥的机器上**按最小权限签发设备证书：
   ```sh
   tenrein cert issue "<设备名>" \
     --scopes "read,input,approve,interrupt" \
     --ttl 90d \
     --out ~/tenrein-transfer-<设备名>/
   ```
   *（可选：`--nodes mac-a,win-b` 限定可访问节点；`--scopes read` 签发纯只读证书。）*
2. 引导用户将 `device.key`、`device.crt`、`root.crt` 复制到新电脑的 `~/.tenrein/keys/`（`roster.json` 可不复制，连上任意一个在线节点就会自动拉取完整名册）。
3. 让新电脑加入同一 EasyTier 网络（`skills/tenrein-mesh/SKILL.zh-CN.md`），然后执行 `tenrein node list` 与 `tenrein ls` 验证。

---

## 流程 4：连接手机网页或桌面控制端

- **手机浏览器扫码直连**（无需在手机安装客户端证书）：
  在主控或任意节点运行：
  ```sh
  tenrein web
  ```
  手机连入同一 EasyTier/局域网后扫终端二维码即可使用。
- **桌面双栏独立窗口**：
  ```sh
  tenrein desktop
  ```

---

## 流程 5：吊销丢失设备证书 / 移除退役节点

- **立即吊销丢失设备证书**（同步到全网节点并在 mTLS 握手阶段立即拦截）：
  ```sh
  tenrein cert list
  tenrein cert revoke <CERT_ID>
  ```
- **移除退役节点**（从名册删除、吊销其节点证书并全网同步）：
  ```sh
  tenrein node remove <节点ID或名称>
  ```
