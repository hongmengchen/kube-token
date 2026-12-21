# 变更记录

更早的版本见 [GitHub Releases](https://github.com/hongmengchen/kube-token/releases)。

## [0.9.8] - 2026-12-19

- 统一终端入口和到期提醒状态，拆分刷新、键盘操作与结果展示逻辑。
- 与 npm Token 共用下载校验模块，核验 npm 包完整性及平台程序。

## [0.9.7] - 2026-12-18

- 通过 npm 分发多平台程序和自更新，GitHub Release 保留 Harness Desk 插件包。

## [0.9.6] - 2026-12-18

- 新增 npm 分发渠道，保留原有二进制和 HD 插件发布。

## [0.9.5] - 2026-12-17

- 分开提醒 Kubernetes 当前凭据与其他配置的到期情况。点击砚青提醒可打开对应终端。详见[版本说明](releases/v0.9.5.md)。

## [0.9.4] - 2026-12-16

- 从 Vault 获取凭据或写入配置时，保留用户和配置文件列表，在底部显示当前步骤。等待 Vault 时可查看耗时并按 Esc 取消。 详见[版本说明](releases/v0.9.4.md)。

## [0.9.3] - 2026-12-16

- LDAP 登录默认等待上限从 30 秒调整为 2 分钟，可配置 `login_timeout`。连接和 TLS 握手各设 10 秒上限。
- 手动获取时分阶段显示耗时，支持 Esc 取消，失败后可按 v 重试。隐藏原始登录 URL 和未经筛选的服务端错误正文。
- 新增 `kube-token doctor`，不带登录信息检查 Vault 健康状态。

## [0.9.2] - 2026-12-16

- 启用「值班员」系列的蓝色六边形机器人，终端根据可用空间选择六行或三行像素版。
- 独立终端、Harness Terminal 和 Harness Desk 使用同一角色。HD 插件的侧栏和引导页共用项目 SVG。

## [0.9.1] - 2026-12-15

- 发布适用于 Harness Desk v1.2.1 及以上版本的 Windows x64 终端插件，保留独立版和 Harness Terminal 入口。
- 插件校验程序摘要，使用独立版的本地配置，按 Esc 返回 Desk。

## [0.9.0] - 2026-12-15

- 支持 Harness Terminal v1 插件协议，提供离线清单和返回提示，保留原命令与配置。
- 修正 Windows 测试环境的文件权限与目录兼容性检查。

## [0.8.1] - 2026-12-10

### 变更

- Agent skill 改由统一 skills 仓库维护，按锁定提交内嵌到二进制；源码保留生成副本，支持 `go install`。
- CI 和发布流程校验锁定 skill；开发测试要求隔离用户配置和凭据，避免 Windows 测试写入真实文件。

## [0.8.0] - 2026-11-18

### 新增

- **Vault 登录缓存**：第一次按 `v` 输入密码换到 client token 后存本机（`session.json`，`0600`），之后取 token **不用再输密码**；密码本身从不落盘
- **自动更新（可开关）**：TUI 里按 `a` 打开/关闭，写进配置 `auto_update`。打开后启动时和每分钟检查一次，token 过期或 10 分钟内到期就免密换新并写回、验证
- `kube-token refresh [--force]`：非交互免密换 token 并写入，适合 cron / launchd 定时跑
- `kube-token logout`：清掉本机保存的 Vault 登录
- 有 `VAULT_TOKEN` 环境变量时优先用它，不读本机缓存
- 快过期（24 小时内）的 Vault 登录会先调 `token/renew-self` 续期再使用
- 列表页第三行显示 `a 自动更新 [开/关]` 和当前登录状态（剩多久 / 按 v 登录一次 Vault）

### 变更

- 配置改了地址、认证方式、路径或用户名后，旧的 Vault 登录自动作废，需要重新按 `v` 登录
- Vault 登录被拒（403）时清掉本地缓存，并提示重新输入一次密码

### 安全

- `session.json` 在配置目录下（macOS `~/Library/Application Support/kube-token/`，Linux `~/.config/kube-token/`），权限 `0600`，已加入 `.gitignore`

## [0.7.0] - 2026-11-18

### 新增

- kube-token 有了自己的标志：`docs/logo.svg`（六边形 + 菱形）
- TUI 左上角用纯文字画出同系列的招牌（六边形 + K），标题、统计和更新状态排在它右边；不依赖图片、字体或终端图形支持

## [0.6.2] - 2026-11-18

### 变更

- Windows 安装脚本默认装到 `%USERPROFILE%\.local\bin`，和 hmck 管理的其他工具一致
- 安装时清理旧的 `%LOCALAPPDATA%\kube-token` 二进制和 PATH 项

## [0.6.1] - 2026-11-18

### 安全

- release 附带 `checksums.txt`，安装脚本、`kube-token upgrade` 和 hmck 安装/升级都会校验 SHA-256
- 自更新先下载到同目录临时文件，校验通过后才原子替换；校验失败不会动原文件

### 新增

- 提供 Windows ARM64 原生构建（共 6 个平台）
- 增加 push / PR CI，发布前跑 gofmt、vet、test

### 变更

- 安装脚本的默认目录统一为 `~/.local/bin`（root 为 `/usr/local/bin`），与 npm-token / hmck 一致
- 安装脚本的强调色改成中性灰蓝，不再使用紫色

## [0.6.0] - 2026-11-18

### 新增

- TUI 标题栏显示当前版本
- 启动时检查 GitHub 最新版；有新版时状态行提示，按 `U` 在界面内升级自身
