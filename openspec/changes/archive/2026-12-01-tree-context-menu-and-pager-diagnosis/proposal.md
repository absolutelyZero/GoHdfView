# Proposal

## Why

用户提出两项需求：（1）左侧对象树的文件根节点目前没有右键菜单，希望能右键直接「关闭文件」或在系统文件管理器中定位文件；（2）E:/tools_demo/bigh5/hd2d.res.h5 的 /results/nodes/Direction 通过「在独立窗口打开数据表」（Cmd/Ctrl+Shift+D）打开独立窗口后，看不到翻页与快速跳转功能。

重新核对最新代码（HEAD 516bf6e / tag v0.2.0）后确认：独立数据表窗口确实存在（main.go 的 detachedTableView/openTableInWindow），分页与定位逻辑也已在 DataTable 中实现（table_view.go 的 pager/locateBar）。对目标数据集取证：/results/nodes/Direction 为二维 uint16、shape (37, 1531109)、chunks (1, 65536)，总元素 56,651,033，不触发元素总数溢出；其列数 1531109 远超 defaultPageCols=50，理应出现列分页与定位输入。因此「看不到」不是数据规模或功能缺失，而是独立窗口的布局问题：detachedTableView 在 DataTable 外层又包了一层 ui.Column(c).Fill()，与主窗口的 dataView/workspace 调用链相比多了一层填充约束，怀疑把表格底栏（pager 与 locateBar）挤出可视区。本次变更一方面补齐文件根节点右键菜单，另一方面把「独立窗口内分页与定位必须可见」固化为可验证契约，并给出排查与修复方向。

## What Changes

- 在左侧对象树的文件根节点上增加右键上下文菜单，包含「关闭文件」与「打开文件所在目录」两项，复用既有文件操作语义。
- 「打开文件所在目录」复用 mygo.Shell.ShowItemInFolder(path)（项目已用于 CSV 导出的「打开文件夹」），不再自建 os/exec 平台命令；文件不可定位时给出非模态错误提示。
- 排查并修复独立数据表窗口内看不到翻页与快速跳转的问题：核实 detachedTableView 的外层 Column.Fill() 嵌套是否压缩了表格高度、把底栏挤出可视区，并与主窗口 dataView/workspace 的调用链对照。
- 把「独立窗口内行分页、列分页、坐标定位必须可见且可用」写成可验证需求，覆盖 hd2d.res.h5 的 /results/nodes/Direction 这类超宽二维数据集。
- 不改分页尺寸（沿用 100 行 × 50 列）与 HDF5 读取策略。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- viewer-shell: 为对象树的文件根节点新增右键上下文菜单（关闭文件、打开文件所在目录），扩展「菜单与快捷键」的用户可见行为。
- detached-table-window: 强化独立数据表窗口内底栏（行分页、列分页、快速定位）必须可见且可用的契约，覆盖超宽二维数据集。

## Impact

- 代码：internal/view/tree.go（对象树行挂 ContextMenu）、main.go（应用/窗口层关闭文件与定位文件回调、独立窗口布局排查与修复）、internal/view/table_view.go 与 internal/view/table.go（仅在排查需要时调整底栏可见性或布局约束）。
- 依赖：复用 github.com/egoist/mygo v0.10.0 的 ui.ContextMenu、m.Item().Chosen() 与 mygo.Shell.ShowItemInFolder；不引入新的 Go 依赖，保持 CGO_ENABLED=0 纯 Go 构建。
- 文档：docs/ 下更新对象树右键菜单与独立窗口翻页/定位的用户说明与排查指引。
- 兼容性：不改 HDF5 读取接口、分页尺寸与既有菜单项；无破坏性变更。