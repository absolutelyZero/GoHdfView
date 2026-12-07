package view

// 创建虚拟数据集的对话框、对象树多选与右键入口。
// 选择逻辑是视图层组件，真实读取由 App.info/reader 按虚拟节点分派；全程不写源文件。

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	libhdf5 "github.com/scigolib/hdf5"
	"github.com/egoist/mygo/ui"

	"gohdfview/internal/hdf5"
)

// virtualSelection 是对象树的多选集合（由 mygo List 负责 Ctrl/⌘ 与 Shift 选择）。
var virtualSelection ui.Selection[hdf5.NodeID]

// virtualSelected 保留给既有逻辑读取；UI 通过 SyncVirtualSelection 同步。
var virtualSelected = map[hdf5.NodeID]bool{}

// VirtualDialogState 是单页创建对话框的全部设置项。
type VirtualDialogState struct {
	Open            bool
	Name            string
	Axis            string
	AxisIndex       int
	Members         []VirtualMember
	TypeAuto        bool
	TypeChoice      string
	FillText        string
	Err             string
	Shape           string
	Type            string
	Exists          bool
	BaseShapes      string
	ProjectedShapes string
}

func NewVirtualDialogState(members []VirtualMember) *VirtualDialogState {
	s := &VirtualDialogState{
		Name: "VirtualDataset", Axis: "0", AxisIndex: 0,
		Members: append([]VirtualMember(nil), members...),
		TypeAuto: true, FillText: "0",
	}
	s.AxisIndex, _ = strconv.Atoi(s.Axis)
	return s
}

// Refresh 根据当前设置重新计算预览与错误。
// Recompute 在没有 UI 上下文时刷新设置项的校验与预览，供测试调用。
func (s *VirtualDialogState) Recompute(app *App) {
	s.Err, s.Shape, s.Type, s.BaseShapes, s.ProjectedShapes = "", "", "", "", ""
	if len(s.Members) < 2 {
		s.Err = "请至少选择两个数据集"
		return
	}
	// 解析每个成员的切片输入（空表示整集），再据投影形状计算预览。
	for i := range s.Members {
		m := &s.Members[i]
		if m.Info == nil {
			s.Err = "成员缺少形状信息"
			return
		}
		label := "成员"
		if m.Node != nil {
			label = m.Node.Path
		}
		sl, err := parseSliceText(m.SliceText, m.Info.Rank)
		if err != nil {
			s.Err = fmt.Sprintf("成员 %s 切片：%v", label, err)
			return
		}
		m.Slice = sl
	}
	bases := make([]string, 0, len(s.Members))
	projs := make([]string, 0, len(s.Members))
	for _, m := range s.Members {
		bases = append(bases, hdf5.FormatShape(m.Info.Shape))
		ps, err := memberProjectedShape(&m)
		if err != nil {
			s.Err = err.Error()
			return
		}
		projs = append(projs, hdf5.FormatShape(ps))
	}
	s.BaseShapes = strings.Join(bases, " → ")
	s.ProjectedShapes = strings.Join(projs, " → ")
	shape, dt, err := validateVirtualMembers(s.Members, s.AxisIndex)
	if err != nil {
		s.Err = err.Error()
		return
	}
	s.Shape = hdf5.FormatShape(shape)
	if s.TypeAuto {
		s.Type = dt.Describe()
	} else {
		d := parseTypeChoice(s.TypeChoice)
		if err := validateTypeChoice(d); err != nil {
			s.Err = err.Error()
			return
		}
		s.Type = d.Describe()
	}
	if strings.TrimSpace(s.Name) == "" {
		s.Err = errVDSName.Error()
		return
	}
	if _, err := strconv.ParseFloat(s.FillText, 64); err != nil {
		s.Err = "填充值必须是数值"
		return
	}
	s.Exists = false
	if app != nil {
		// 重名判定覆盖当前对象树全部节点（普通数据集、组与虚拟数据集）。
		for _, n := range app.nodes {
			if n != nil && n.Name == s.Name {
				s.Exists = true
				break
			}
		}
	}
	if s.Exists {
		s.Err = "名称已存在，请另取一个"
	}
}

// Refresh 重算对话框预览（UI 与测试共用）。
func (s *VirtualDialogState) Refresh(app *App) { s.Recompute(app) }

func (s *VirtualDialogState) CanCreate() bool { return s.Err == "" }

// virtualDialog 画单页对话框。
func virtualDialog(c *ui.Context, app *App, s *VirtualDialogState) {
	ui.Modal(c, &s.Open, func() {
		ui.Column(c).Gap(7).Padding(16).Children(func() {
			ui.Text(c, "创建虚拟数据集").FontSize(18).FontWeight(600)
			ui.Text(c, "仅在当前会话组合所选数据集，不修改源文件。").FontSize(12).TextColor(ColMute)

			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "名称").Width(80)
				ui.TextInput(c, &s.Name).Grow(1)
			})
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "拼接轴").Width(80)
				axisOptions := []string{}
				if len(s.Members) > 0 && s.Members[0].Info != nil {
					for i := 0; i < s.Members[0].Info.Rank; i++ {
						axisOptions = append(axisOptions, fmt.Sprintf("%d", i))
					}
				}
				ui.Combobox(c, &s.Axis, axisOptions).Grow(1)
			})
			if n, err := strconv.Atoi(s.Axis); err == nil {
				s.AxisIndex = n
			} else {
				s.AxisIndex = 0
			}

			ui.Text(c, "成员（顺序即拼接顺序；切片 start:count，空=整集）").FontSize(12)
			ui.Column(c).Gap(3).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, "成员").Width(250).TextColor(ColDim).FontSize(11)
					ui.Text(c, "切片").Width(180).TextColor(ColDim).FontSize(11)
					ui.Text(c, "转置").Width(52).TextColor(ColDim).FontSize(11)
					ui.Text(c, "操作").Width(140).TextColor(ColDim).FontSize(11)
				})
				for i := range s.Members {
					i := i
					ui.Row(c).Gap(8).Children(func() {
						m := s.Members[i]
						label := m.Node.Path
						if m.Info != nil {
							label += " " + hdf5.FormatShape(m.Info.Shape)
						}
						ui.Text(c, label).Width(250).Grow(0)
						if m.Info != nil && m.Info.Rank > 0 {
							sliceText := s.Members[i].SliceText
							ui.TextInput(c, &sliceText).Width(180).Placeholder("start:count,…")
							s.Members[i].SliceText = sliceText
						}
						if m.Info != nil && m.Info.Rank == 2 {
							tr := s.Members[i].Transpose
							ui.Checkbox(c, &tr, "转置").Width(52)
							s.Members[i].Transpose = tr
						}
						ui.Row(c).Gap(4).Width(140).Children(func() {
							if i > 0 {
								GhostButton(c, "上移", func() {
									s.Members[i-1], s.Members[i] = s.Members[i], s.Members[i-1]
								})
							}
							if i < len(s.Members)-1 {
								GhostButton(c, "下移", func() {
									s.Members[i+1], s.Members[i] = s.Members[i], s.Members[i+1]
								})
							}
							GhostButton(c, "移除", func() {
								s.Members = append(s.Members[:i], s.Members[i+1:]...)
							})
						})
					})
				}
			})

			// 每帧根据最新输入重新解析切片并计算预览，保证实时校验与创建结果一致。
			s.Recompute(app)

			ui.Row(c).Gap(8).Children(func() {
				ui.Checkbox(c, &s.TypeAuto, "自动统一类型")
				if !s.TypeAuto {
					ui.TextInput(c, &s.TypeChoice)
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "填充值").Width(80)
				ui.TextInput(c, &s.FillText)
			})

			ui.Text(c, "基础形状："+s.BaseShapes).Font(FontMono).FontSize(12)
			ui.Text(c, "投影形状："+s.ProjectedShapes).Font(FontMono).FontSize(12)
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "最终："+s.Shape).Font(FontMono).FontSize(12)
				ui.Text(c, "类型："+s.Type).Font(FontMono).FontSize(12)
			})
			if s.Err != "" {
				ui.Text(c, s.Err).TextColor(ColWarnBg)
			}
			ui.Row(c).Gap(8).Children(func() {
				AccentButton(c, "创建", func() {
					// 用最新输入重新解析切片，确保创建结果与所见预览一致。
					s.Recompute(app)
					if !s.CanCreate() || app == nil {
						return
					}
					fill, _ := strconv.ParseFloat(s.FillText, 64)
					var dt hdf5.DatatypeInfo
					if s.TypeAuto {
						_, dt, _ = validateVirtualMembers(s.Members, s.AxisIndex)
					} else {
						dt = parseTypeChoice(s.TypeChoice)
					}
					v, err := NewVirtualDataset(s.Name, s.Members, s.AxisIndex, dt, fill)
					if err == nil {
						if err := RegisterVirtualDataset(app, v); err == nil {
							app.Select(v.Node.ID)
							if app.invalidate != nil {
								app.invalidate()
							}
						}
					}
					s.Open = false
				})
				GhostButton(c, "取消", func() { s.Open = false })
			})
		})
	})
}

// parseSliceText 解析 "start:count,start:count" 形式的每轴切片输入。
// 空串或 "all" 表示整集；各轴段数须等于 rank，start/count 为非负整数且 count>0。
func parseSliceText(text string, rank int) ([]AxisSlice, error) {
	t := strings.TrimSpace(text)
	if t == "" || strings.EqualFold(t, "all") {
		return nil, nil
	}
	parts := strings.Split(t, ",")
	if len(parts) != rank {
		return nil, fmt.Errorf("需要 %d 个轴段，实际 %d 个", rank, len(parts))
	}
	out := make([]AxisSlice, rank)
	for i, p := range parts {
		kv := strings.Split(strings.TrimSpace(p), ":")
		if len(kv) != 2 {
			return nil, fmt.Errorf("第 %d 轴格式应为 start:count", i)
		}
		start, err1 := strconv.ParseUint(strings.TrimSpace(kv[0]), 10, 64)
		count, err2 := strconv.ParseUint(strings.TrimSpace(kv[1]), 10, 64)
		if err1 != nil || err2 != nil || count == 0 {
			return nil, fmt.Errorf("第 %d 轴 start/count 非法或 count<=0", i)
		}
		out[i] = AxisSlice{Start: start, Count: count}
	}
	return out, nil
}

func parseTypeChoice(text string) hdf5.DatatypeInfo {
	var d hdf5.DatatypeInfo
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "float64", "double", "f64":
		d.Class, d.Size = libhdf5.ClassFloat, 8
	case "float32", "float", "f32":
		d.Class, d.Size = libhdf5.ClassFloat, 4
	case "int8":
		d.Class, d.Size, d.Signed = libhdf5.ClassInteger, 1, true
	case "int16":
		d.Class, d.Size, d.Signed = libhdf5.ClassInteger, 2, true
	case "int32":
		d.Class, d.Size, d.Signed = libhdf5.ClassInteger, 4, true
	case "int64":
		d.Class, d.Size, d.Signed = libhdf5.ClassInteger, 8, true
	case "uint8":
		d.Class, d.Size = libhdf5.ClassInteger, 1
	case "uint16":
		d.Class, d.Size = libhdf5.ClassInteger, 2
	case "uint32":
		d.Class, d.Size = libhdf5.ClassInteger, 4
	case "uint64":
		d.Class, d.Size = libhdf5.ClassInteger, 8
	}
	return d
}

// VirtualSelection 返回对象树使用的多选集合（供 ListState.Selection 挂载）。
func VirtualSelection() *ui.Selection[hdf5.NodeID] { return &virtualSelection }

// SyncVirtualSelection 把 List 的多选结果同步到 view 层集合。
func SyncVirtualSelection() {
	virtualSelected = map[hdf5.NodeID]bool{}
	for id := range virtualSelection.All() {
		virtualSelected[id] = true
	}
}

// ToggleVirtualSelected 切换一个数据集的多选状态（供测试与菜单调用）。
func ToggleVirtualSelected(app *App, id hdf5.NodeID) {
	if app == nil {
		return
	}
	node := app.nodes[id]
	if node == nil || node.Kind != hdf5.KindDataset {
		return
	}
	if virtualSelected[id] {
		delete(virtualSelected, id)
		virtualSelection.Remove(id)
	} else {
		virtualSelected[id] = true
		virtualSelection.Add(id)
	}
}

// ClearVirtualSelection 清空多选集合。
func ClearVirtualSelection() {
	virtualSelected = map[hdf5.NodeID]bool{}
	virtualSelection.Clear()
}

// datasetMenu 为数据集行提供「创建虚拟数据集…」入口。
func (app *App) datasetMenu(m *ui.Menu, id hdf5.NodeID) {
	// 右键用于打开菜单，不应改动多选集合；
	// MenuKeepsSelection 已保证右键不会清掉原有选择，加入/移出只由菜单项显式触发。
	if m.Item("加入/移出虚拟数据集选择").Chosen() {
		ToggleVirtualSelected(app, id)
		if app.invalidate != nil {
			app.invalidate()
		}
	}
	if m.Item("创建虚拟数据集…").Disabled(!canCreateVirtual(app)).Chosen() {
		VirtualCreate(app)
	}
}

// virtualMenu 为虚拟数据集节点提供「关闭虚拟数据集…」入口。
// 关闭只从当前会话的对象树与注册表中注销该实例，不修改源文件、不影响其它节点。
func (app *App) virtualMenu(m *ui.Menu, id hdf5.NodeID) {
	if m.Item("关闭虚拟数据集").Chosen() {
		RemoveVirtualDataset(app, id)
		virtualSelection.Remove(id)
		delete(virtualSelected, id)
		if app.invalidate != nil {
			app.invalidate()
		}
	}
}

// GetVirtualDatasets 返回当前会话内全部虚拟数据集（按节点地址排序）。
func GetVirtualDatasets(app *App) []*VirtualDataset {
	if app == nil {
		return nil
	}
	out := make([]*VirtualDataset, 0, len(app.virtual))
	for _, v := range app.virtual {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node.ID.Address < out[j].Node.ID.Address })
	return out
}

// RemoveVirtualDatasetsForFile 注销所有引用指定文件的虚拟数据集。
// 返回被注销的虚拟数据集节点 ID。
func RemoveVirtualDatasetsForFile(app *App, file string) []hdf5.NodeID {
	if app == nil {
		return nil
	}
	var removed []hdf5.NodeID
	for _, v := range GetVirtualDatasets(app) {
		for _, m := range v.Members {
			if m.Node != nil && m.Node.ID.File == file {
				removed = append(removed, v.Node.ID)
				break
			}
		}
	}
	for _, id := range removed {
		RemoveVirtualDataset(app, id)
	}
	return removed
}

func canCreateVirtual(app *App) bool {
	n := 0
	for id := range virtualSelected {
		if node := app.nodes[id]; node != nil && node.Kind == hdf5.KindDataset {
			if info, err := app.info(node); err == nil && info.Datatype.IsNumeric() {
				n++
			}
		}
	}
	return n >= 2
}

func selectedVirtualMembers(app *App) []VirtualMember {
	var out []VirtualMember
	for id := range virtualSelected {
		if node := app.nodes[id]; node != nil && node.Kind == hdf5.KindDataset {
			if info, err := app.info(node); err == nil && info.Datatype.IsNumeric() {
				out = append(out, VirtualMember{Node: node, Info: info})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node.Path < out[j].Node.Path })
	return out
}

// VirtualCreate 从当前多选打开创建对话框。
// VirtualDialogUI 在主窗口每帧绘制创建对话框；供 main.go 调用。
func VirtualDialogUI(c *ui.Context, app *App) {
	if app != nil && app.virtualDialog != nil && app.virtualDialog.Open {
		virtualDialog(c, app, app.virtualDialog)
	}
}

func VirtualCreate(app *App) {
	if app == nil || !canCreateVirtual(app) {
		return
	}
	if app.virtualDialog == nil {
		app.virtualDialog = NewVirtualDialogState(selectedVirtualMembers(app))
	} else {
		app.virtualDialog.Members = selectedVirtualMembers(app)
	}
	app.virtualDialog.Refresh(app)
	app.virtualDialog.Open = true
	if app.invalidate != nil {
		app.invalidate()
	}
}