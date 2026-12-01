# Design

## Context

现状与取证（基于 HEAD 516bf6e / v0.2.0）：

- user 报告独立数据表窗口（标题「Direction — hd2d.res.h5」，右上角「导出 CSV」按钮）打开后看不到翻页与快速跳转。截图与源码对照确认该窗口由 main.go 的 openTableInWindow / detachedTableView 创建，每个窗口持有独立 view.App，复用同一只读文档句柄，打开时 SelectPath 到选中数据集。
- 目标数据集 /results/nodes/Direction 为二维 uint16，shape (37, 1531109)，chunks (1, 65536)，总元素 56,651,033，不触发 table.go 中 ElemCount==math.MaxUint64 && Overflow 的失败提示；其列数远超 defaultPageCols=50，按 table_view.go 的 pager 逻辑应显示列分页。
- internal/view/table_view.go 的 DataTable 依次构建 tableToolbar→tableBody→pager→locateFailure；pager 在 l.OK=false 或 l.Scalar 时不会绘制，但对本数据集均不成立。行分页固定底部左侧、列分页固定底部右侧、locateBar 居中。
- 关键疑点：detachedTableView 用 ui.Column(c).Fill().Background(view.ColBg).Children(...) 包裹内容，自绘标题栏后直接调用 view.DataTable(c, st)；而 DataTable 内部本身又以 ui.Column(c).Fill() 承载底栏。与主窗口 dataView→workspace 的调用链相比，独立窗口多了一层 Column.Fill() 约束，怀疑压缩了可用高度，把 pager/locateBar 挤出窗口可视区，表现为「看不到翻页与跳转」。
- main.go 已有 mygo.Shell.ShowItemInFolder(path) 的用法（CSV 导出的「打开文件夹」按钮），可直接复用于「打开文件所在目录」。
- internal/view/tree.go 的 Tree(c,*App) 使用 ui.Outline，未挂 ContextMenu；mygo v0.10.0 提供 Element.ContextMenu(build func(m *Menu)) Element 与 m.Item(label).Chosen()。

约束：仅规划，不在本次变更中实现代码；所有 artifact 用中文并保留 SHALL/MUST；依赖栈保持 CGO_ENABLED=0 纯 Go。

## Goals / Non-Goals

**Goals:**

- 在对象树文件根节点提供右键菜单（关闭文件、打开文件所在目录），复用既有语义与 mygo.Shell.ShowItemInFolder。
- 查明并消除独立数据表窗口内翻页/定位不可见的原因，使超宽二维数据集在该窗口内也能看到并使用行分页、列分页与坐标定位。
- 把上述行为固化为可验证需求与回归测试；保持分页尺寸与读取策略不变。

**Non-Goals:**

- 不新增窗口拆分、拖拽分离或改动独立窗口的打开入口与标题栏样式。
- 不改分页尺寸（100 行 × 50 列）、不实现虚拟滚动条拖拽跳转。
- 不修改 HDF5 解析库或读取策略。

## Decisions

### 决策 1：右键菜单挂在文件根节点，复用既有文件操作

给对象树的文件根节点行挂 ContextMenu，菜单项「关闭文件」调用 main.go 既有 closeFile()，「打开文件所在目录」读取当前文档 doc.Path() 后调用 mygo.Shell.ShowItemInFolder。理由：文件根节点是文件的唯一代表，挂在根节点上语义清晰；复用既有操作避免行为分叉。

### 决策 2：菜单呈现跟随窗口菜单模式

ContextMenu 在 SystemMenus（默认）下为系统右键菜单，在 PopoverMenus 下为弹出式菜单；实现时与窗口现有菜单呈现保持一致，不强行切换。理由：避免同一应用内右键菜单风格与顶栏菜单割裂。

### 决策 3：打开目录复用 mygo.Shell.ShowItemInFolder

以当前文档 doc.Path() 调用 mygo.Shell.ShowItemInFolder(path)，由 mygo 按平台在系统文件管理器中定位文件；本项目已在 CSV 导出的「打开文件夹」中使用该 API。理由：避免自建 os/exec 平台命令与参数注入风险，零新依赖。文件不存在或路径不可用时给出非模态提示，不关闭文件。

### 决策 4：独立窗口底栏可见性排查与修复

首要假设：detachedTableView 外层 ui.Column(c).Fill() 与 DataTable 内部 ui.Column(c).Fill() 嵌套，压缩了表格可用高度，把 pager/locateBar 挤出可视区。实施时先对照主窗口 dataView→workspace 的调用链复现：若主窗口可见而独立窗口不可见，移除或调整外层 Fill/高度约束，使 DataTable 获得与主窗口相同的高度分配，pager 与 locateBar 正常绘制。若对照后仍不可见，再检查 l.OK/l.Scalar、l.Rank、l.Cols 与窗口最小尺寸。理由：取证显示数据与分页逻辑本身正常，差异集中在独立窗口的布局容器。

### 决策 5：把可见性写成契约并加回归测试

在 detached-table-window 的 delta spec 中新增：独立窗口内行分页、列分页与快速定位必须可见可用，覆盖超宽二维数据集；tasks 中加入对照主窗口调用链验证嵌套 Fill、以及在独立窗口内断言「下一屏/右侧列/定位」文本可见的回归测试。理由：用可测试场景锁定行为，防止布局回归。

### 决策 6：不改分页尺寸与缓存策略

defaultPageRows=100、defaultPageCols=50、quickLocateMax=4 与页缓存保持不变。取证表明该数据集单行/切片读取为毫秒级，现有按需读取已满足浏览；改动尺寸会影响既有测试与用户习惯。

## Risks / Trade-offs

- [外层 Column.Fill() 移除后独立窗口背景或标题栏布局变化] → 只调整高度约束，保留深色主题与自绘标题栏；回归测试同时断言标题栏与底栏均可见。
- [ContextMenu 挂载后树行点击/选中被右键干扰] → 实现时先选中行再弹菜单，复用 ui.Outline 列表选中态；任务中验证菜单项作用于当前文件节点。
- [ShowItemInFolder 在文件已移除或路径无效时无反馈] → 先检查路径存在性，失败时通过 setError 显示非模态提示，保持文件与视图不变。
- [极窄窗口下底栏控件挤压] → 独立窗口默认 1000×700、主窗口最小 800×520；回归测试在默认尺寸下验证，极端尺寸作为已知前提记录，不在本次改布局尺寸。

## Migration Plan

无数据或接口迁移。实施后：用户可在文件根节点右键看到两项菜单；在 hd2d.res.h5 选中 /results/nodes/Direction 并打开独立窗口后，底栏应显示行分页、列分页与快速定位。回滚时移除树节点 ContextMenu 挂载、恢复 detachedTableView 原布局与 spec delta 即可。

## Open Questions

- 独立窗口底栏不可见的最终根因需实施阶段对照主窗口调用链确认；本变更以「外层 Column.Fill() 嵌套」为首要假设，若被否定则按决策 4 的备选清单继续排查。