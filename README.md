<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/horizontal-dark.png">
    <img src="docs/brand/horizontal.png" width="292" alt="Kube Token">
  </picture>
</h1>

<p align="center">管理 kubeconfig 凭据，查看到期状态并手动更新。</p>

[标识与下载](docs/brand/README.md) · [更新记录](CHANGELOG.md) · [Harness Terminal](https://github.com/hongmengchen/harness-terminal) · [Harness Desk](https://github.com/hongmengchen/harness-desk)

[![CI](https://github.com/hongmengchen/kube-token/actions/workflows/ci.yml/badge.svg)](https://github.com/hongmengchen/kube-token/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/hongmengchen/kube-token)](https://github.com/hongmengchen/kube-token/releases)
[![License](https://img.shields.io/github/license/hongmengchen/kube-token)](LICENSE)

![Kube Token 用户与凭据列表](docs/screenshot.png)

*当前 TUI 界面使用隔离的示例配置；截图不含真实凭据。*

一个终端 TUI：粘贴一个新 token，直接替换 kubeconfig 里对应 user 的旧 token。界面样式来自共享的 [tui](https://github.com/hongmengchen/tui) 主题库。

给 EKS / K8s 这类需要手动更新 `users[].user.token` 的场景用。启动、选 user、粘 token、回车，剩下的备份和验证都由它做。

当前界面见上方截图。

## Harness Desk 2 原生入口

`v2/plugin.json` 声明 Windows x64 的 CLI 和 TUI，均使用包根目录的 `kube-token.exe`。后台直接调用 `kube-token --hd-check-v2`，无需交互。成功输出时退出码为 0，标准输出只有一个 JSON 对象，例如 `{"protocol":2,"status":"ok","message":"凭据检查通过"}`。状态以 `status` 为准，`message` 为固定文案。旧版 `plugin.json`、`--plugin-manifest` 和独立构建保留。

只汇报 `~/.kube/config` 当前上下文的内联凭据。JWT 已到期或集群返回 401 时报告 `invalid`。探测成功且剩余时间不超过 10 分钟时报告 `expiring`。缺少明确目标、需要外部认证、403、网络错误或证书配置不安全均返回 `unknown`。不会因其他用户已过期而把当前用户标为失效。`/version` 反映该次请求的结果，无法证明所有资源都可访问。

## Harness Desk 插件

新版插件启用后会随 HD 在后台检查。开启砚青后，点击临期或失效提醒可直接进入 Kube Token。当前凭据和其他配置的到期提醒分开，其他配置按最早到期时间汇总。

`kube-token alerts --json` 只输出时间及固定状态码。后台读取扫描范围内的内联 JWT，在默认文件 `~/.kube/config` 中仅向当前上下文明确对应的 HTTPS 集群请求 `/version`。401 表示凭据被拒，403 不判为过期。网络故障或需要跳过证书校验时标为待核实。其他配置仅在本地检查到期时间。不会调用 kubectl、执行 exec 插件、读取外部 tokenFile、登录 Vault 或自动换新。

[Harness Desk](https://github.com/hongmengchen/harness-desk) v1.2.1 及以上的 Windows x64 版支持这个可选插件。准备好 Node.js 24，在「插件 → 发现」中找到 **Kube Token** 并安装。点击侧栏的「Kube」，再点击右上角的「在终端打开」。在工具主界面按 Esc 退出。

```powershell
hd discover
hd install kube-token --yes
hd run kube-token --tui
hd run kube-token --json -- --version
```

HD 插件包与独立版复用同一份 Windows 可执行文件。校验程序和查看使用说明不读取凭据。在 HD 终端中确认的修改会影响共用 kubeconfig。卸载插件保留用户配置。请勿在参数中传递凭据。

## Harness Terminal 插件

可以独立使用，也可以从 [Harness Terminal](https://github.com/hongmengchen/harness-terminal) 的终端列表打开。两种入口使用同一个可执行文件和现有配置。退出插件后返回管理器。

```sh
hmck install kube-token
hmck run kube-token
hmck plugin lock kube-token
hmck plugin unlock kube-token
hmck upgrade kube-token
```

[插件清单](plugin.json) 随二进制一同发布。运行 `kube-token --plugin-manifest` 可离线查看，不读取用户配置。使用 `hmck plugin disable kube-token` 停用管理器入口，`hmck plugin enable kube-token` 恢复。停用和锁定只约束管理器，独立命令仍可使用。

## 特性

- **多 kubeconfig 扫描**：自动读取 `$KUBECONFIG`（多个文件用 `:` 或 `;` 分隔）、`~/.kube/config`、`~/.kube/*.{yaml,yml,conf}`，列出所有 user
- **JWT 过期倒计时**：解析 token 里的 `exp`，直接显示「剩 14m02s」或「已过期 3h」
- **剪贴板直读**：`ctrl+y` 从系统剪贴板取 token，不用手动粘贴
- **Vault 直接取 token**：`v` 输入一次密码，自动登录 Vault、调 creds 接口拿服务账号 token 并写入 kubeconfig；地址、挂载点、角色都只存在本机配置里，不随仓库分发
- **免密自动更新**：登录一次后把 Vault 登录（client token，不是密码）存在本机，之后 `v` 和自动更新都不再问密码；按 `a` 打开开关，token 到期前 10 分钟自动换新并验证。也可以交给 cron / launchd 跑 `kube-token refresh`
- **自动备份**：写入前存成 `config.bak.<时间戳>`，权限 `0600`
- **写入后校验**：从文件回读确认 token 真的变了，再请求集群 `/version` 验证认证是否生效
- **优先官方 kubectl**：有 `kubectl` 就用它写；没有时会问你要不要**一键安装官方 kubectl**（从 `dl.k8s.io` 下载并校验 sha256），不想装再用内置方式直接改 YAML——注释、键顺序、其它字段都会保留
- **版本与自升级**：标题栏显示当前版本；独立二进制从 npm 检查更新、校验 SHA-512 后替换自身
- **单二进制**：Go 编译，macOS / Linux / Windows（amd64 / arm64）都能直接跑，不需要 Python、Node、kubectl 之类外部命令
- **非交互模式**：`-set-token` 给脚本用，一条命令搞定
- **自带 agent skill**：`kube-token skill` 把用法说明装进 `~/.claude/skills`（安装时也会问一次），内容和程序版本一致，升级时自动刷新

## 安装

一条命令，自动识别系统和架构（macOS / Linux / Windows Git Bash）：

```bash
curl -fsSL https://raw.githubusercontent.com/hongmengchen/kube-token/main/install.sh | sh
```

Windows PowerShell：

```powershell
irm https://raw.githubusercontent.com/hongmengchen/kube-token/main/install.ps1 | iex
```

支持 macOS、Linux、Windows 的 amd64 / arm64。安装脚本需要 Node.js 和 npm，使用 npm 安装并校验包。

安装脚本委托 npm 管理命令入口；独立二进制仍可用 `kube-token upgrade` 更新。

默认使用 npm 的全局安装位置。指定版本和命令目录（Unix 命令目录需以 `/bin` 结尾）：

```bash
curl -fsSL https://raw.githubusercontent.com/hongmengchen/kube-token/main/install.sh | sh -s -- -b /usr/local/bin -v v0.6.1
```

也可以通过 `npm install -g @hongmengchen/kube-token` 安装，或者用 Go 自己编：

```bash
go install github.com/hongmengchen/kube-token@latest
```

## 使用

```bash
kube-token
```

| 按键 | 作用 |
| --- | --- |
| `↑` `↓` / `j` `k` | 选择 user |
| `enter` | 进入输入页 / 下一步 / 应用 |
| `v` | 从 Vault 登录取 token（需先按 `c` 配好；登录过一次后免密） |
| `a` | 开关自动更新：token 到期前从 Vault 自动换新 |
| `c` | 编辑 Vault 配置（只存本机） |
| `ctrl+y` | 从剪贴板读取 token |
| `r` | 重新扫描 kubeconfig |
| `esc` | 返回上一页 |
| `q` / `ctrl+c` | 退出 |

没有 `kubectl` 的时候，确认页回车后会先问你：

```
kube-token  ! 没有找到 kubectl

  用官方 kubectl 写入最稳妥，行为和命令行完全一致；
  也可以不装，由本程序直接改 YAML（照样先备份，注释和其它字段保留）。

  enter 一键安装官方 kubectl  ·  n 不安装，用内置方式  ·  esc 返回
```

一键安装会从 `dl.k8s.io` 下载对应平台的官方二进制，校验 sha256 后放到 kube-token 自己所在的目录（这个目录本来就在 `PATH` 里），不会动系统包管理器。过程用的是和 `kube-token upgrade` 同一套动画：旋钮 + 进度条 + 百分比/大小/速度 → 校验并安装 → 接着写入 token。

非交互（适合脚本、新设备初始化）：

```bash
# 自动挑当前 context 的 user
kube-token -set-token "$NEW_TOKEN"

# 指定 user / 文件
kube-token -set-token "$NEW_TOKEN" -user dev-sa -file ~/.kube/prod.yaml

# 只看看扫到了什么
kube-token -list

# 缺 kubectl 时先装官方 kubectl 再写入（脚本里的“一键安装”）
kube-token -set-token "$NEW_TOKEN" -install-kubectl

# 免密从 Vault 换 token（到期前才换；可放 cron / launchd）
kube-token refresh
kube-token refresh --force   # 还没到期也换

# 忘掉本机保存的 Vault 登录
kube-token logout
```

`-set-token` 的退出码：`0` 成功，`1` 写入失败，`2` 已写入但验证失败（会打印回滚命令）。`refresh` 同理，还没到期时打印剩余时间并以 `0` 退出，适合定时任务。

## 从 Vault 获取 token

如果你的 token 来自 Vault（比如 Kubernetes secrets engine 的 `creds/<role>`），不用再手动 `vault write` 复制粘贴：

```bash
kube-token
# 第一次：按 c 填写配置，ctrl+s 保存；按 v 输入一次 Vault 密码
# 之后：按 v 直接拿 token（免密），或按 a 打开自动更新
```

程序直接走 Vault 的 HTTP API，**不需要安装 vault CLI**，也不需要预先 `vault login` 或设置 `VAULT_ADDR`。

### 配置

按 `c` 打开的配置项：

| 字段 | 说明 | 示例 |
| --- | --- | --- |
| Vault 地址 | Vault 的访问地址 | `https://vault.example.com` |
| 认证方式 | `ldap` / `userpass` / `token` | `ldap` |
| 认证路径 | 认证方法的挂载点，一般同认证方式 | `ldap` |
| 用户名 | 认证用的用户名（`token` 方式留空） | `alice` |
| 密钥路径 | 读取 token 的 API 路径（不含开头的 `/v1/`） | `<mount>/creds/<role>` |
| 请求参数 | 调用密钥接口时带的参数，写成 `k=v,k2=v2` | `kubernetes_namespace=<namespace>` |
| 目标文件 | 写入哪个 kubeconfig，留空用列表里选中的 | 留空 |
| 目标 user | 写入哪个 user，留空用列表里选中的 | 留空 |

保存位置（权限 `0600`，只在本机，不会出现在仓库里）：

- macOS：`~/Library/Application Support/kube-token/config.yaml`
- Linux：`~/.config/kube-token/config.yaml`
- Windows：`%AppData%\kube-token\config.yaml`

内容就是上面这些字段：

```yaml
addr: https://vault.example.com
auth:
    method: ldap
    path: ldap
    username: alice
secret:
    path: <mount>/creds/<role>
    params:
        kubernetes_namespace: <namespace>
```

还有几个不在表单里的可选项，需要时手动编辑这个文件（`auto_update` 也可以在 TUI 里按 `a` 切换）：

```yaml
login_timeout: 2m             # 可选，使用 Vault 密码登录时的等待上限
namespace: <vault-namespace>   # 多租户 Vault 才需要，会变成 X-Vault-Namespace
auto_update: true              # token 到期前自动换新（等同 TUI 里按 a）
tls:
    ca_cert: /path/to/ca.pem   # 公司自签证书
    insecure: true             # 跳过证书校验，仅用于内网测试
```

### 排查 Vault 登录超时

运行 `kube-token doctor`。命令只向配置的 Vault 地址发送一次 `GET /v1/sys/health`，不发送密码或 Vault 令牌，不读取和改写 kubeconfig。健康接口的 HTTP 429 在响应确认节点已解封且为 standby 时表示备用节点。健康检查成功只说明能访问该节点，LDAP 登录、权限和令牌签发需要分别验证。

LDAP 登录默认最多等待 2 分钟。其他密码登录、续期、令牌签发默认各 30 秒。TCP 连接和 TLS 握手各有 10 秒上限。可在配置根级写入 `login_timeout: 150s`，只调整密码登录上限。TUI 保存配置时会保留该值。

按 `v` 后界面显示当前步骤和耗时。按 `Esc` 可取消本次等待，迟到的结果不会打开确认页。已经完成的登录可能已保存在本机。超时后不会自动重发密码，按 `v` 可手动重试。若反复在等待登录响应时超时，请向管理员提供发生时间、步骤和耗时，检查 Vault 请求转发与认证服务状态。

### 流程与安全

1. 用你的密码调用 `auth/<path>/login/<username>` 换 Vault client token
2. 用这个 client token 调 `POST /v1/<密钥路径>`，取 `data.service_account_token`（也兼容 `token` / KV v2 的 `data.data.token`）
3. 拿到 token 后进确认页，来源显示 `Vault`；enter 才会真正写进 kubeconfig
4. 密码只在登录那一次用，不落盘；换到的 Vault client token（不是密码）存到本机 `session.json`（`0600`），之后 `v` 和自动更新都直接用它，快到期时先 `renew-self` 续期

登录失败会显示请求阶段和脱敏后的错误（比如 `invalid username or password`），密码输错不会有副作用。token 已经取到但文件写入失败时，回退到列表重来即可。

### Windows 定时刷新

在 HD 插件中登录 Vault，打开「启用过期前自动刷新」，再点击「安装定时任务」。独立命令也可管理同一个任务。

```powershell
kube-token schedule install
kube-token schedule status
kube-token schedule remove
```

任务仅在当前用户登录时运行，不保存 Windows 密码。安装后，任务根据配置目标的 JWT 到期时间排期，通常提前 10 分钟启动。新令牌有效期很短时，最早在有效期过半后再次启动。关闭自动刷新、没有目标或无法判断到期时间时，任务保留但不设触发器。

Windows 发行包使用同目录的无窗口启动器 `kube-token-refresh.exe`。它等待 `kube-token.exe refresh --if-expiring` 完成并返回真实退出码。正常完成后按新到期时间重新排期，失败通常两分钟后重试。仅当到点后进程中断、未能重新排期时，计划任务才按一分钟间隔兜底。HD 面板和 `schedule status` 会显示下次计划时间。

升级或通过其他工具更换 kubeconfig 后，在 HD 中点「升级为无窗口任务」或使用新版可执行文件执行 `schedule install`，可覆盖旧任务并同步调度副本。用 `where.exe kube-token` 和 `kube-token version` 确认命令路径和版本。PATH 里的独立 CLI 与调度副本可不同，更新插件不会覆盖独立 CLI。移除任务会同时清理调度副本和启动器。

从源码直接运行 `go build` 时使用系统 Windows Script Host 静默启动。构建发行版时先执行 `go build -trimpath -ldflags "-s -w -H=windowsgui" -o cmd/kube-token-refresh/launcher.exe ./cmd/kube-token-refresh`，再执行 `go build -tags native_scheduler -o kube-token.exe .`，无需 Windows Script Host。

Vault 预设仅保存表单配置。HD 将登录绑定到 Vault 地址、命名空间和认证身份，切换到其他身份后需要登录。旧版 HD 如果用 `~/.vault-token` 存储登录，升级后请在 HD 中重新登录一次。

### 自动更新（免密）

登录一次后，Vault 的 client token 会存在本机：

| 系统 | 位置 |
| --- | --- |
| macOS | `~/Library/Application Support/kube-token/session.json` |
| Linux | `~/.config/kube-token/session.json` |
| Windows | `%AppData%\kube-token\session.json` |

这个文件只包含 Vault 地址、认证方式、用户名和 client token，权限 `0600`；**密码从不落盘**。client token 快到期时，程序会先调 `auth/token/renew-self` 续期，所以正常情况下只需要输一次密码；只有 Vault 那边允许的最长有效期到了、或 token 被回收，才需要重新登录。

- 列表里按 `a` 打开/关闭自动更新，写进 `config.yaml` 的 `auto_update`，下次打开保持
- 打开后：TUI 启动时和开着时每分钟检查一次；目标 user 的 token 过期或 10 分钟内到期，就免密换新、写入、验证，不弹确认页，完成后在列表下面留一行结果
- 目标 user 取配置里的「目标 user / 目标文件」，留空就用当前 context；`exec` 插件自己会续期、不是 JWT 的 token 判断不了到期时间，这两种都不动
- 还没登录过时不会替你输密码：列表提示「按 v 登录一次 Vault」，登录后自动更新就接管
- TUI 关着也能更新，用 `kube-token refresh` 放定时任务：

```bash
# 每 10 分钟看一眼，快过期才换；还没到期时直接退出，不写文件
*/10 * * * * /path/to/kube-token refresh >> ~/.local/state/kube-token-refresh.log 2>&1
```

- 也认 `VAULT_TOKEN` 环境变量：设置了就优先用它，不会写 `session.json`
- `kube-token logout` 随时清掉本机保存的 Vault 登录；之后 `v` 会重新问密码

## 更新

```bash
kube-token upgrade          # 更新到最新版本
kube-token upgrade --check  # 只检查，不下载
kube-token upgrade --force  # 版本相同也重新安装
```

独立二进制从 npm 查询版本、下载并校验包的 SHA-512，再原子替换程序。npm 安装的命令由 npm 管理，请运行 `npm update -g @hongmengchen/kube-token`。

终端里运行会有一个升级动画：检查版本 → 下载进度条（大小、百分比、速度）→ 替换文件 → 完成。`--check`、管道、CI 这类非终端场景自动退回逐行纯文本，不会往日志里塞控制字符。

TUI 标题栏显示当前版本和更新提示。独立二进制可按 `U` 更新；npm 安装的命令会提示使用 `npm update -g`。

> 从 `v0.1.0` 升上来是第一次：那个版本还没有 `upgrade` 子命令，需要先用安装脚本重装一次，之后就能用 `kube-token upgrade` 了。

## 它做了什么

1. 扫描 kubeconfig，解析每个 user 的 token 和 JWT 过期时间
2. 选中的条目：备份文件 → 写入新 token
   - 有 `kubectl`：`kubectl config set-credentials <user> --token=<new>`（结果更稳，和命令行行为一致）
   - 没有 `kubectl`：先问要不要一键安装官方 kubectl；选择不装（或装失败）就由程序直接改 YAML 节点
3. 重新解析文件，确认 token 确实写进去了（不一致就报错）
4. CLI、TUI 和 Vault 刷新写入后统一通过内置 HTTP 客户端验证。回读本次选中的用户、集群和新 token，请求对应集群的 `/version`，不切换或借用 `current-context`。目标不唯一、关联变化或回读值不一致时停止验证。403 仍按权限受限提示
5. 结果页会标明这次用的是「官方 kubectl」还是「内置方式」，验证失败时保留备份并给出回滚命令

## 安全说明

- token 只在内存和你本机的 kubeconfig 里，不联网、不上报、不写日志
- 界面上只显示掩码（头 8 位 + 尾 4 位）
- 文件写入优先交给 `kubectl`；没有它就原地改 YAML 节点（保留注释和其它字段），原文件备份在同目录 `backups/` 下（`<文件名>.bak.<时间戳>`，最多保留最近 5 份）
- 备份文件权限 `0600`
- npm 包和自更新使用 SHA-512 校验，校验失败不会覆盖原文件
- Vault 的公司内部地址、挂载点、角色、用户只写在本地配置里（`0600`），不进入程序、不进入仓库；仓库 `.gitignore` 也屏蔽了 `config.yaml`
- 登录过的 Vault client token 存在本机 `session.json`（`0600`，和 kubeconfig 里的 token 同等敏感）；不想要就 `kube-token logout`，或在自动更新里关掉不代表清除登录

如果某个 user 用的是 `exec` 插件（例如 `aws eks get-token`），TUI 会在详情里标注「exec 自动续期」——这种 user 写死 token 可能和插件冲突，一般不需要用它。

## 给 agent 用

Claude Code / 兼容 agent skill 的唯一维护源是本仓库的 [`skills/kube-token-use/SKILL.md`](skills/kube-token-use/SKILL.md)，合入 `main` 后自动同步到 [hongmengchen/skills](https://github.com/hongmengchen/skills)。它写清了 agent 该走的非交互路径（`list` → 取 token → `-set-token` → 读退出码）、回滚方式，以及「不回显 token、不提交 kubeconfig、不猜 user」这几条硬约束。CLI 相关的用法和人读的是同一套，TUI 只留给人。

skill 内嵌在二进制里，可以直接装到全局目录，让**所有**项目里的 agent 都能读到：

```bash
kube-token skill           # 写到 ~/.claude/skills/kube-token/SKILL.md（旧版本会覆盖）
kube-token skill -print    # 只把内容打到 stdout，不写文件
kube-token skill -dir /path/to/skills   # 换个根目录
```

- 内容与编译该版本时锁定的 skill 配套（`go:embed`）；运行发布的二进制不需要联网拉取 skill
- 运行 `kube-token upgrade` 后，如果之前装过 skill，会自动用新版本刷新一次
- npm 安装后可按需运行 `kube-token skill` 安装说明

## 开发

构建需要 Go 1.24+。`skills/kube-token-use/SKILL.md` 为唯一维护源，编译时通过 `go:embed` 直接嵌入二进制，并在合入 `main` 后经 `.github/workflows/sync-skills.yml` 自动同步到 [hongmengchen/skills](https://github.com/hongmengchen/skills)。

完整测试仅在不挂载用户目录、凭据或配置的隔离环境中运行，不要在 Windows 主机上直接执行：

```bash
gofmt -l .
go vet ./...
go test ./...
go build -o kube-token .
```

push / PR 会跑 CI；打 tag 会构建六个平台程序供 npm 发布，并在 GitHub Release 保留 HD 插件 ZIP。

## 参与

- [CHANGELOG](CHANGELOG.md) · [CONTRIBUTING](CONTRIBUTING.md)
- 安全问题请按 [SECURITY](SECURITY.md) 走私密报告，不要公开贴真实 token、kubeconfig 或公司内部地址

## License

本项目采用 [MIT](LICENSE) 协议，Copyright (c) 2026 chenliang。
