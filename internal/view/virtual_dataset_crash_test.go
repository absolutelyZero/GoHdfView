package view

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	h5 "gohdfview/internal/hdf5"
)

// virtualFixture 构造一个已注册并选中的会话内虚拟数据集。
func virtualFixture(t *testing.T) (*App, *VirtualDataset) {
	t.Helper()
	app := NewApp()
	src := newFake()
	root := src.root
	app.nodes[root.ID] = root
	app.roots = []h5.NodeID{root.ID}
	app.loaded[root.ID] = true
	m1 := VirtualMember{Info: numericInfo(1, []uint64{3}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{5}, 4, false)}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterVirtualDataset(app, v); err != nil {
		t.Fatal(err)
	}
	app.Select(v.Node.ID)
	return app, v
}

// TestVirtualNodeMetadataSafe 是创建后崩溃的回归测试：
// 虚拟节点 doc=nil，直接调用 n.Info()/n.Attributes() 会解引用空句柄。
func TestVirtualNodeMetadataSafe(t *testing.T) {
	app, v := virtualFixture(t)

	if _, err := v.Node.Info(); !errors.Is(err, h5.ErrNotDataset) {
		t.Fatalf("虚拟节点 Info 应返回 ErrNotDataset，实际 %v", err)
	}
	if _, err := v.Node.Attributes(); !errors.Is(err, h5.ErrClosed) {
		t.Fatalf("虚拟节点 Attributes 应返回 ErrClosed，实际 %v", err)
	}
	if info, err := app.NodeInfo(v.Node); err != nil || info.ElemCount != 8 {
		t.Fatalf("App.NodeInfo = %+v, err=%v", info, err)
	}
	if attrs, err := app.NodeAttributes(v.Node); err != nil || len(attrs) != 0 {
		t.Fatalf("App.NodeAttributes = %+v, err=%v", attrs, err)
	}
	if chip := TypeChip(app, v.Node); chip != "uint32" {
		t.Fatalf("TypeChip = %q", chip)
	}
}

// TestVirtualNodeInspectorAndMetadataRender 复现「选择创建后程序退出」：
// 创建后当前对象切到虚拟节点，检查器与元数据视图每帧都会读取它。
func TestVirtualNodeInspectorAndMetadataRender(t *testing.T) {
	app, _ := virtualFixture(t)
	views := map[string]func(c *ui.Context){
		"检查器": func(c *ui.Context) { Inspector(c, app) },
		"元数据": func(c *ui.Context) { Metadata(c, app) },
	}
	for name, view := range views {
		t.Run(name, func(t *testing.T) {
			tt := ui.NewTester(view, 800, 600)
			tt.Frame()
			if !tt.HasText("V") {
				t.Fatalf("%s 应显示虚拟数据集名称 V，实际 %q", name, tt.Texts())
			}
		})
	}
}
