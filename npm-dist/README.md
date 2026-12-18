# npm 分发

四个仓库各自维护 `npm-release.yml`：从 main 手动选择已有稳定版和 `dry-run`，流程校验 tag 属于 main，读取对应 tag 的成功构建产物，以 SHA-256 校验六个平台二进制后制作 npm 包，并在 Linux、Windows 的临时目录安装及运行版本命令。`publish` 在上述检查后使用 npm Trusted Publishing 发布并回读摘要和 latest；相同版本已存在时只接受完全相同的文件，不覆盖，也不会将 latest 降级。

包名分别为 `@hongmengchen/harness-terminal`、`@hongmengchen/argo-token`、`@hongmengchen/kube-token` 和 `@hongmengchen/npm-token`。命令分别为 `hmck`、`argo-token`、`kube-token`、`npm-token`。包不含安装脚本，使用 Node 启动对应平台的原生二进制；HT 内置更新器可直接下载和校验 npm tarball，不要求用户安装 Node。

首次发布前需创建对应 npm 包并配置 Trusted Publisher：owner `hongmengchen`，仓库为对应项目，workflow `npm-release.yml`，允许直接发布，使用 GitHub 托管 runner 和 OIDC，不存长期令牌。维护人按 npm 的首次发布和审核流程操作；配置后及时完成首次发布。源码合并前不要运行发布任务。

GitHub Release 只保留版本说明及 HD 所需的插件 ZIP，六个平台程序由 npm 分发。构建产物保留 30 天；过期后可对对应 tag 手动运行 `release.yml` 重新构建产物，再重试 npm 发布，不会覆盖已有 Release。历史版本仍可从其原有 GitHub 资产补发。

发布顺序：先上线支持 npm 校验的 HD 目录生成器，再发布工具。工具的 GitHub Release 创建后，及时运行对应 npm 发布任务；在 npm 包可用前，目录校验会失败并保留现有目录，随后定时任务可重试。插件 ZIP 在发布前会与同次构建的 Windows 程序比对。
