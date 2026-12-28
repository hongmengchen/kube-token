## 页面空白修复

- 修复 `2.0.12` 构建包缺失共享控件脚本 `ui/credential-ui.js` 导致的打开页面空白问题（已将 `harness-core` 的 `credential-ui.js` 注入逻辑合入主线发布）。
- 保留 `2.0.12` 的 Windows 定时刷新任务 XML UTF-16LE + BOM 修复与错误输出透传。
