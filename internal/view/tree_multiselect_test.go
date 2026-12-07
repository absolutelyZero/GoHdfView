package view

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTreeMultiSelectHighlight 断言平台多选修饰键（macOS ⌘ / 其他平台 Ctrl）多选后，
// 所有被选行都按设计稿高亮：类型图标为琥珀色 ColAccent、行底色为 ColSelRow；普通单击仍只留一行。
func TestTreeMultiSelectHighlight(t *testing.T) {
	treeFilter, treeApplied = "", ""
	ClearVirtualSelection()
	defer func() {
		treeFilter, treeApplied = "", ""
		ClearVirtualSelection()
	}()

	src := newFake()
	src.addDataset(src.root, "one")
	src.addDataset(src.root, "two")
	src.addDataset(src.root, "three")
	app := NewApp()
	if err := app.SetSource(src); err != nil {
		t.Fatalf("SetSource: %v", err)
	}
	tt := ui.NewTester(themedTree(app), 900, 600)
	tt.Frame()

	if err := tt.Click("one"); err != nil {
		t.Fatalf("Click one: %v", err)
	}
	tt.Frame()
	if err := tt.ClickWith(ui.Cmd, "two"); err != nil {
		t.Fatalf("Cmd/Ctrl-Click two: %v", err)
	}
	tt.Frame()

	if got := virtualSelection.Len(); got != 2 {
		t.Fatalf("平台多选修饰键应有 2 行，实际 %d", got)
	}
	for _, name := range []string{"one", "two"} {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("缺少 %s 行，texts %q", name, tt.Texts())
		}
		band := ui.Rect{X: 0, Y: r.Y, W: 900, H: r.H}
		if !hasAccent(tt.Image(), band) {
			t.Fatalf("多选行 %s 的类型图标应为琥珀色 ColAccent", name)
		}
		if got := pixelAt(tt.Image(), 820, r.Y+r.H/2); !sameRGB(got, ColSelRow, 1) {
			t.Fatalf("多选行 %s 的底色应为 ColSelRow %v，实际 %v", name, ColSelRow, got)
		}
	}

	// 普通单击第三行后回到单选：前两行恢复普通样式。
	if err := tt.Click("three"); err != nil {
		t.Fatalf("Click three: %v", err)
	}
	tt.Frame()
	if got := virtualSelection.Len(); got != 1 {
		t.Fatalf("普通单击应单选 1 行，实际 %d", got)
	}
	for _, name := range []string{"one", "two"} {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("缺少 %s 行，texts %q", name, tt.Texts())
		}
		band := ui.Rect{X: 0, Y: r.Y, W: 900, H: r.H}
		if hasAccent(tt.Image(), band) {
			t.Fatalf("单选切换后 %s 不应再有琥珀色图标", name)
		}
		if got := pixelAt(tt.Image(), 820, r.Y+r.H/2); sameRGB(got, ColSelRow, 1) {
			t.Fatalf("单选切换后 %s 的底色应恢复普通，实际 %v", name, got)
		}
	}
}

// TestDatasetMenuDoesNotPreAdd 用最小 UI 触发真实右键菜单，验证打开菜单不会预先加入数据集；
// 只有显式切换才改变多选集合。
func TestDatasetMenuDoesNotPreAdd(t *testing.T) {
	ClearVirtualSelection()
	defer ClearVirtualSelection()

	src := newFake()
	ds := src.addDataset(src.root, "data")
	app := NewApp()
	if err := app.SetSource(src); err != nil {
		t.Fatalf("SetSource: %v", err)
	}
	// 展开根节点，使数据集节点注册进 app.nodes（ToggleVirtualSelected 依赖它）。
	app.children(src.root.ID)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Text(c, "data").ContextMenu(func(m *ui.Menu) { app.datasetMenu(m, ds.ID) })
	}, 300, 200)
	tt.Frame()
	if err := tt.RightClick("data"); err != nil {
		t.Fatalf("RightClick data: %v", err)
	}
	menu := tt.Menu()
	want := "加入/移出虚拟数据集选择"
	found := false
	for _, item := range menu {
		if item == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("数据集右键菜单应含 %q，实际 %q", want, menu)
	}
	if virtualSelection.Len() != 0 || virtualSelected[ds.ID] {
		t.Fatalf("仅打开右键菜单不应改变多选集合，实际 sel=%d map=%v", virtualSelection.Len(), virtualSelected)
	}
	ToggleVirtualSelected(app, ds.ID)
	if !virtualSelection.Has(ds.ID) || !virtualSelected[ds.ID] {
		t.Fatalf("显式加入后应包含该数据集")
	}
	ToggleVirtualSelected(app, ds.ID)
	if virtualSelection.Has(ds.ID) || virtualSelected[ds.ID] {
		t.Fatalf("再次切换后应移出该数据集")
	}
}