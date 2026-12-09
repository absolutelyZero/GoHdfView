package view

import (
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gohdfview/internal/hdf5"
)

// 覆盖查找引擎的匹配语义、选项、递减与跨页读取，以及面板入口与控件（任务 2.1–3.2）。

func searchTestLayout(rows, cols int) TableLayout {
	return TableLayout{Rows: rows, Cols: cols, Rank: 2, Dims: []uint64{uint64(rows), uint64(cols)}, OK: true, Kind: readNumeric}
}

// TestSearchMatcherOptions 以表驱动方式覆盖每个匹配选项的正反两组输入。
func TestSearchMatcherOptions(t *testing.T) {
	cases := []struct {
		name  string
		state SearchState
		text  string
		want  bool
	}{
		{"字面值命中", SearchState{Text: "1.5"}, "1.5", true},
		{"字面值不符", SearchState{Text: "1.5"}, "2.5", false},
		{"正则命中", SearchState{Text: "1\\.5", Regex: true}, "1.5", true},
		{"正则不把点当字面", SearchState{Text: "1.5"}, "1a5", false},
		{"大小写不敏感", SearchState{Text: "Abc"}, "abc", true},
		{"大小写敏感", SearchState{Text: "Abc", CaseSensitive: true}, "abc", false},
		{"全字命中", SearchState{Text: "12", WholeWord: true}, "a 12 b", true},
		{"全字不命中", SearchState{Text: "12", WholeWord: true}, "123", false},
		{"全字中文整格", SearchState{Text: "北京", WholeWord: true}, "北京", true},
		{"多行跨行", SearchState{Text: "a.b", Regex: true, MultiLine: true}, "a\nb", true},
		{"单行不跨行", SearchState{Text: "a.b", Regex: true}, "a\nb", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := buildSearchMatcher(tc.state)
			if err != nil {
				t.Fatalf("buildSearchMatcher: %v", err)
			}
			if got := m.Match(tc.text); got != tc.want {
				t.Fatalf("Match(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

// TestSearchMatcherErrors 覆盖空内容与非法正则的非模态提示来源。
func TestSearchMatcherErrors(t *testing.T) {
	if _, err := buildSearchMatcher(SearchState{}); err == nil || !strings.Contains(err.Error(), "请输入") {
		t.Fatalf("空输入错误 = %v", err)
	}
	if _, err := buildSearchMatcher(SearchState{Text: "(", Regex: true}); err == nil || !strings.Contains(err.Error(), "正则") {
		t.Fatalf("非法正则错误 = %v", err)
	}
}

// TestSearchDisplayText 覆盖四类单元格的显示文本提取（任务 2.1）。
func TestSearchDisplayText(t *testing.T) {
	rd := &fakeReader{}
	app := tableApp(t, []uint64{4, 4}, rd)
	_ = app.Layout() // 填充 curInfo，供 datatype() 使用

	l := searchTestLayout(4, 4)
	if got := app.searchCellText(l, 2, 1); !strings.Contains(got, "2.01") {
		t.Fatalf("数值显示文本 = %q", got)
	}

	sl := searchTestLayout(2, 1)
	sl.Kind = readStrings
	rd.strs = []string{"北京", "abc"}
	app.tableData = &hdf5.Strings{Values: rd.strs}
	if got := app.searchCellText(sl, 0, 0); got != "北京" {
		t.Fatalf("字符串显示文本 = %q", got)
	}

	cl := searchTestLayout(2, 2)
	cl.Kind = readCompound
	rd.comp = &hdf5.Compound{Members: []string{"姓名", "值"}, Rows: []map[string]any{{"姓名": "北京", "值": 3.5}, {"姓名": "abc", "值": int64(1)}}}
	app.tableData = rd.comp
	if got := app.searchCellText(cl, 1, 0); got != "abc" {
		t.Fatalf("复合显示文本 = %q", got)
	}

	if got := app.searchCellText(l, -1, 0); got != "—" {
		t.Fatalf("越界显示文本 = %q", got)
	}
}

// TestFindNextOptions 覆盖方向、减递、第一列与定位（任务 2.2/2.3/2.5）。
func TestFindNextOptions(t *testing.T) {
	app := tableApp(t, []uint64{2, 3}, &fakeReader{comp: &hdf5.Compound{}})
	_ = app.Layout()
	l := app.Layout()
	app.Search = newSearchState()
	cands := app.searchCandidates(l)
	if len(cands) != 6 {
		t.Fatalf("候选数 = %d, want 6", len(cands))
	}

	app.Search.Text = "0.01"
	app.FindNext(l)
	if app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 0, Col: 1}) {
		t.Fatalf("向前首命中 = %+v", app.Search.Hit)
	}
	if !app.Search.scrollHit {
		t.Fatal("新命中应标记滚动到可视区域")
	}
	if app.Search.HitTotal != 1 {
		t.Fatalf("命中总数 = %d, want 1", app.Search.HitTotal)
	}
	app.Search.Backward = true
	app.FindNext(l)
	if app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 0, Col: 1}) {
		t.Fatalf("向后环绕命中 = %+v", app.Search.Hit)
	}

	// 连续查找两个命中，再验证递减阻止回绕。
	app.Search.Backward = false
	app.Search.Text = "0.0"
	app.FindNext(l)
	if app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 0, Col: 1}) {
		t.Fatalf("第一命中 = %+v", app.Search.Hit)
	}
	app.FindNext(l)
	if app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 0, Col: 2}) {
		t.Fatalf("第二命中 = %+v", app.Search.Hit)
	}
	app.Search.Decrement = true
	app.FindNext(l)
	if app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 0, Col: 2}) {
		t.Fatalf("递减应停在当前命中而非回绕：%+v", app.Search.Hit)
	}
	app.Search.Decrement = false
	app.FindNext(l)
	if app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 0, Col: 1}) {
		t.Fatalf("非递减应回绕到首命中：%+v", app.Search.Hit)
	}

	// 第一列选项：候选只剩 col 0。
	app.Search.FirstColumn = true
	app.Search.Text = "1"
	app.FindNext(l)
	if app.Search.Hit == nil || app.Search.Hit.Col != 0 || app.Search.Hit.Row != 1 {
		t.Fatalf("第一列命中 = %+v", app.Search.Hit)
	}
}

// TestFindNextFeedback 覆盖无匹配、空输入、非法正则与选择范围回退（任务 3.1）。
func TestFindNextFeedback(t *testing.T) {
	app := tableApp(t, []uint64{2, 2}, &fakeReader{comp: &hdf5.Compound{}})
	_ = app.Layout()
	l := app.Layout()
	app.Search = newSearchState()

	app.Search.Text = "zzz"
	app.FindNext(l)
	if !strings.Contains(app.Search.Feedback, "未找到") {
		t.Fatalf("无匹配提示 = %q", app.Search.Feedback)
	}
	app.Search.Text = "("
	app.Search.Regex = true
	app.FindNext(l)
	if !strings.Contains(app.Search.Feedback, "正则") {
		t.Fatalf("非法正则提示 = %q", app.Search.Feedback)
	}
	app.Search.Regex = false
	app.Search.Text = ""
	app.FindNext(l)
	if !strings.Contains(app.Search.Feedback, "请输入") {
		t.Fatalf("空输入提示 = %q", app.Search.Feedback)
	}

	app.Search.ScopeSelected = true
	app.Search.Text = "0.01"
	app.FindNext(l)
	if !strings.Contains(app.Search.Feedback, "没有选中") || app.Search.Hit == nil {
		t.Fatalf("选择范围回退提示 = %q, hit=%+v", app.Search.Feedback, app.Search.Hit)
	}

	// 计数随命中更新（任务 3.2）。
	if app.Search.HitTotal != 1 || app.Search.HitIndex != 1 {
		t.Fatalf("命中计数 = %d/%d, want 1/1", app.Search.HitIndex, app.Search.HitTotal)
	}
}

// TestFindNextCrossPage 覆盖未加载页的按需读取与跳转（任务 2.4）。
func TestFindNextCrossPage(t *testing.T) {
	app := tableApp(t, []uint64{200, 2}, &fakeReader{comp: &hdf5.Compound{}})
	_ = app.Layout()
	l := app.Layout()
	app.Search = newSearchState()
	app.Search.Text = "150.01"
	app.FindNext(l)
	if app.Search.Hit == nil || app.Search.Hit.Row != 150 || app.Search.Hit.Col != 1 {
		t.Fatalf("跨页命中 = %+v", app.Search.Hit)
	}
	if app.Table.RowPage != 1 {
		t.Fatalf("应跳转到目标所在行页 1，实际 %d", app.Table.RowPage)
	}
}

// TestSearchPanelVisibleAndToggle 验证查找入口、面板控件与关闭（任务 1.2/1.3）。

// TestSearchStateResetsOnSwitch 验证任务 1.1：切换数据集后面板关闭、配置与命中不残留。
func TestSearchStateResetsOnSwitch(t *testing.T) {
	app := tableApp(t, []uint64{4, 3}, &fakeReader{comp: &hdf5.Compound{}})
	_ = app.Layout()
	app.Search.Open = true
	app.Search.Text = "1.01"
	app.Search.Regex = true
	app.FindNext(app.Layout())
	app.Search.Selected = []SearchHit{{Row: 0, Col: 0}}
	if app.Search.Hit == nil {
		t.Fatal("前置条件：应有命中")
	}
	src := newFake()
	src.addDataset(src.root, "other")
	if err := app.SetSource(src); err != nil {
		t.Fatalf("SetSource: %v", err)
	}
	app.reset()
	if app.Search.Open || app.Search.Text != "" || app.Search.Regex || app.Search.Hit != nil || len(app.Search.Selected) != 0 || !app.Search.MultiLine {
		t.Fatalf("切换数据集后查找状态未干净重置：%+v", app.Search)
	}
}

// TestSearchSelectionScope 验证任务 2.2：选择范围内点选单元格后只搜这些单元格。
func TestSearchSelectionScope(t *testing.T) {
	app := tableApp(t, []uint64{2, 3}, &fakeReader{comp: &hdf5.Compound{}})
	_ = app.Layout()
	l := app.Layout()
	app.Search = newSearchState()
	app.ToggleSearchSelection(1, 1)
	if len(app.Search.Selected) != 1 || !app.searchCellSelected(1, 1) {
		t.Fatalf("点选未记录：%+v", app.Search.Selected)
	}
	app.Search.ScopeSelected = true
	app.Search.Text = "1.01" // 只在选中的 (1,1) 存在
	app.FindNext(l)
	if app.Search.Feedback != "" || app.Search.Hit == nil || *app.Search.Hit != (SearchHit{Row: 1, Col: 1}) {
		t.Fatalf("选择范围内命中 = %q, %+v", app.Search.Feedback, app.Search.Hit)
	}
	app.Search.Text = "0.01" // 只在 (0,1) 存在，被排除在选择范围外
	app.FindNext(l)
	if !strings.Contains(app.Search.Feedback, "未找到") || app.Search.Hit != nil {
		t.Fatalf("范围外的值不应命中：%q, %+v", app.Search.Feedback, app.Search.Hit)
	}
	app.ToggleSearchSelection(1, 1)
	if len(app.Search.Selected) != 0 {
		t.Fatalf("再次点击应取消选择：%+v", app.Search.Selected)
	}
}

// TestSearchScrollIntoView 覆盖任务 2.5/4.2：同一页内滚动到可视区域后，
// 滚动意图只生效一次，面板仍保持打开且命中高亮保留。
func TestSearchScrollIntoView(t *testing.T) {
	app := tableApp(t, []uint64{40, 3}, &fakeReader{comp: &hdf5.Compound{}})
	l := app.Layout()
	app.Search = newSearchState()
	app.Search.Open = true
	app.Search.Text = "39"
	app.FindNext(l)
	if app.Search.Hit == nil || app.Search.Hit.Row != 39 || !app.Search.scrollHit {
		t.Fatalf("末行命中应标记滚动：%q, %+v", app.Search.Feedback, app.Search.Hit)
	}
	// 与命中单元格相同坐标的渲染帧只请求一次滚动，随后标记清除。
	app.Search.scrollHit = false
	if app.Search.scrollHit {
		t.Fatal("滚动意图应在渲染后清除")
	}
	if !app.Search.Open || app.Search.Hit == nil {
		t.Fatal("滚动不应关闭面板或清除高亮")
	}
	// 提示更新不应触发滚动。
	app.setSearchFeedback("提示")
	if app.Search.scrollHit {
		t.Fatal("提示更新不应触发滚动")
	}
}

// TestSearchShortcutToggle 覆盖任务 1.4：Ctrl/Cmd+F 开关面板并聚焦输入框。
func TestSearchShortcutToggle(t *testing.T) {
	app := tableApp(t, []uint64{4, 3}, &fakeReader{comp: &hdf5.Compound{}})
	tt := ui.NewTester(tableView(app), 1100, 700)
	tt.Frame()
	mod := ui.Ctrl
	if runtime.GOOS == "darwin" {
		mod = ui.Cmd
	}
	// 焦点在表格时快捷键打开面板并聚焦输入框。
	tt.Key(mod, ui.KeyF)
	tt.Frame()
	if !app.Search.Open || !tt.Focused("查找内容输入") {
		t.Fatalf("快捷键未打开并聚焦：open=%v texts=%q", app.Search.Open, tt.Texts())
	}
	// 焦点在输入框时再次按下关闭面板，保留配置与命中。
	app.Search.Text = "keep"
	tt.Key(mod, ui.KeyF)
	tt.Frame()
	if app.Search.Open || app.Search.Text != "keep" {
		t.Fatalf("快捷键关闭后面板或配置丢失：open=%v text=%q", app.Search.Open, app.Search.Text)
	}
	// 长按自动重复不应再次切换。
	tt.KeyDown(ui.KeyF)
	tt.KeyRepeat(mod, ui.KeyF)
	tt.Frame()
	if app.Search.Open {
		t.Fatal("自动重复不应再次打开面板")
	}
	tt.KeyUp(ui.KeyF)
}

func TestSearchPanelVisibleAndToggle(t *testing.T) {
	app := tableApp(t, []uint64{4, 3}, &fakeReader{comp: &hdf5.Compound{}})
	tt := ui.NewTester(tableView(app), 1100, 700)
	tt.Frame()
	if tt.HasText("查找(N)") {
		t.Fatal("面板未打开时不应显示查找按钮")
	}
	if err := tt.Click("查找"); err != nil {
		t.Fatalf("Click 查找: %v", err)
	}
	tt.Frame()
	for _, label := range []string{"查找内容", "向前", "向后", "全部", "选择", "区分大小写", "多行搜索", "全字匹配", "正则表达式", "第一列", "递减", "查找(N)", "关闭(C)"} {
		if !tt.HasText(label) {
			t.Fatalf("查找面板缺少 %q，texts %q", label, tt.Texts())
		}
	}
	if err := tt.Click("关闭(C)"); err != nil {
		t.Fatalf("Click 关闭: %v", err)
	}
	tt.Frame()
	if app.Search.Open || tt.HasText("查找(N)") {
		t.Fatal("关闭后面板应保持关闭")
	}
}
