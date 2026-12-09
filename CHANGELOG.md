# 更新日志

本文件记录用户可感知的功能变更，按时间倒序排列。

## [v0.5.0] - 2026-12-09

### 新增

- 数据集查看界面增加「查找」入口（非模态面板），支持在数值、字符串与复合数据集的单元格显示文本中搜索。
  - 方向：向前 / 向后；范围：全部 / 选择（点选单元格后限定搜索范围）。
  - 选项：区分大小写、多行搜索（默认启用）、全字匹配、正则表达式、第一列、递减（每次查找前回退一格）。
  - 命中后复用坐标定位到目标单元格并高亮，面板保持打开；显示当前命中序号与总数。
  - 无匹配、空输入、非法正则与选择范围回退均给出非模态提示，不阻塞表格浏览。
  - 跨页按需读取未加载区域；主窗口与独立表格窗口共用同一入口。
  - 支持 `Ctrl+F` 快捷键呼出/关闭查找面板（macOS 为 `⌘F`），打开时聚焦查找内容输入框。

### 本次更新（v0.5.0）

- 数据集查看界面新增「查找」面板：按单元格显示文本搜索数值、字符串、复合与失败占位单元格；支持向前/向后、全部/选择范围、区分大小写、多行搜索（默认启用）、全字匹配、正则表达式、第一列与递减选项。
- 命中后复用坐标定位跳转到目标分页，并将视口滚动到命中单元格使其落入可视区域后高亮；面板保持打开，显示当前命中序号与总数。无匹配、空输入、非法正则与选择范围回退均给出非模态提示。
- 支持 `Ctrl+F` 呼出/关闭查找面板（macOS 为 `⌘F`），打开时聚焦查找内容输入框；主窗口与独立表格窗口共用同一入口。
- 保留 Windows amd64 与 macOS（Intel amd64 / Apple Silicon arm64）构建产物；纯 Go 实现，不依赖 HDF5 C 库与 WebView2，只读，不修改被打开的文件。

What's new in v0.5.0:

- Added a Find panel to the dataset view: search cells by their displayed text across numeric, string, compound and failure-placeholder cells. Options include forward/backward direction, all/selection scope, case sensitivity, multi-line search (on by default), whole word, regular expressions, first column only, and decrement.
- A hit reuses coordinate jump to switch to the covering page, then scrolls the viewport so the cell becomes visible before highlighting it. The panel stays open and shows the current hit index and total. No-match, empty input, invalid regex and selection-scope fallback are reported with non-modal hints.
- Press `Ctrl+F` (`⌘F` on macOS) to toggle the Find panel; it focuses the search input when opened. The main window and the detached table window share the same entry.
- Windows amd64 and macOS (Intel amd64 / Apple Silicon arm64) builds are provided. Pure Go, no HDF5 C library or WebView2, read-only; opened files are never modified.
