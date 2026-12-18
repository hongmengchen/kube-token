# npm 分发

四个仓库各自维护 `npm-release.yml`：从 main 手动选择已有的稳定版 GitHub Release 和 `dry-run`，流程校验 tag 属于 main，下载该版本六个平台的二进制，以 Release 的 SHA-256 校验后制作一个 npm 包，并在 Linux、Windows 的临时目录安装及运行版本命令。`publish` 在上述检查后使用 npm Trusted Publishing 发布并回读摘要和 latest；相同版本已存在时只接受完全相同的文件，不覆盖，也不会将 latest 降级。

包名分别为 `@hongmengchen/harness-terminal`、`@hongmengchen/argo-token`、`@hongmengchen/kube-token` 和 `@hongmengchen/npm-token`。命令分别为 `hmck`、`argo-token`、`kube-token`、`npm-token`。包不含安装脚本，使用 Node 启动对应平台的原生二进制；HT 内置更新器可直接下载和校验 npm tarball，不要求用户安装 Node。

首次发布前需创建对应 npm 包并配置 Trusted Publisher：owner `hongmengchen`，仓库为对应项目，workflow `npm-release.yml`，允许直接发布，使用 GitHub 托管 runner 和 OIDC，不存长期令牌。维护人按 npm 的首次发布和审核流程操作；配置后及时完成首次发布。源码合并前不要运行发布任务。

为兼容已安装的 HT 和 HD 插件目录，现有 GitHub Release 二进制和插件 ZIP 暂时保留。npm 包未发布或版本不可用时，HT 回退原渠道；已发现 npm 版本后若下载或 SHA-512 校验失败则中止，不会悄悄换源。等新 HT 普及并完成兼容验证后，再评估精简旧资产。
