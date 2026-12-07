package view

import (
	"strings"
	"testing"

	h5 "gohdfview/internal/hdf5"
	"github.com/egoist/mygo/ui"
)

// multiVirtualApp 建两个形状与成员注入值都不同的虚拟数据集，注册到同一 App。
// 两个成员分别位于两个虚拟数据集的第 0 列，读值恒定为 value+1，便于按列区分来源。
func multiVirtualApp(t *testing.T) (*App, []h5.NodeID, []*memReader) {
	t.Helper()
	app := NewApp()
	src := newFake()
	root := src.root
	app.nodes[root.ID] = root
	app.roots = []h5.NodeID{root.ID}
	app.loaded[root.ID] = true
	dt := numericInfo(2, []uint64{2, 1}, 8, true).Datatype
	readers := make([]*memReader, 2)
	for i := 0; i < 2; i++ {
		shape := []uint64{2, 1}
		info := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: dt}
		values := []float64{float64(i*10 + 1), float64(i*10 + 2)}
		readerInfo := &h5.DatasetInfo{Rank: 2, Shape: []uint64{3, 1}, MaxShape: []uint64{3, 1}, Datatype: dt}
		readers[i] = &memReader{info: readerInfo, values: []float64{values[0], values[1], 90, 91}}
		node := &h5.Node{
			ID: h5.NodeID{File: "mem" + string(rune('a'+i)), Kind: h5.KindDataset, Path: "/m" + string(rune('a'+i))},
			Name: "m" + string(rune('a'+i)), Path: "/m" + string(rune('a'+i)), Kind: h5.KindDataset,
		}
		node2 := &h5.Node{
			ID: h5.NodeID{File: "mem" + string(rune('a'+i)) + "2", Kind: h5.KindDataset, Path: "/m" + string(rune('a'+i)) + "2"},
			Name: "m" + string(rune('a'+i)) + "2", Path: "/m" + string(rune('a'+i)) + "2", Kind: h5.KindDataset,
		}
		info2 := &h5.DatasetInfo{Rank: 2, Shape: []uint64{1, 1}, MaxShape: []uint64{1, 1}, Datatype: dt}
		v, err := NewVirtualDataset("V"+string(rune('A'+i)), []VirtualMember{{Node: node, Info: info}, {Node: node2, Info: info2}}, 0, dt, 0)
		if err != nil {
			t.Fatal(err)
		}
		v.readMember = func(m *VirtualMember, s, c []uint64) (*h5.Slice, error) {
			idx := 0
			if strings.Contains(m.Node.Path, "b") {
				idx = 1
			}
			return readers[idx].ReadSlice(m.Node, s, c)
		}
		v.readMemberStrided = func(m *VirtualMember, rs, cs, rr, cr, sr, sc uint64) (*h5.Slice, error) {
			idx := 0
			if strings.Contains(m.Node.Path, "b") {
				idx = 1
			}
			return readers[idx].ReadStrided(m.Node, rs, cs, rr, cr, sr, sc)
		}
		if err := RegisterVirtualDataset(app, v); err != nil {
			t.Fatal(err)
		}
	}
	ids := []h5.NodeID{GetVirtualDatasets(app)[0].Node.ID, GetVirtualDatasets(app)[1].Node.ID}
	return app, ids, readers
}

func TestMultipleVirtualDatasetsCoexistAndIsolate(t *testing.T) {
	app, ids, _ := multiVirtualApp(t)
	if len(app.virtual) != 2 {
		t.Fatalf("virtual count = %d", len(app.virtual))
	}
	if ids[0] == ids[1] || GetVirtualDatasets(app)[0].Shape[0] != 3 {
		t.Fatalf("ids = %v shape = %v", ids, GetVirtualDatasets(app)[0].Shape)
	}
	if kids := app.children(app.roots[0]); len(kids) != 2 || kids[0] != ids[0] || kids[1] != ids[1] {
		t.Fatalf("tree kids = %v", kids)
	}
	rd := app.reader()
	for i, id := range ids {
		sl, err := rd.ReadSlice(app.nodes[id], []uint64{0, 0}, []uint64{2, 1})
		if err != nil {
			t.Fatal(err)
		}
		want := []float64{float64(i*10 + 1), float64(i*10 + 2)}
		if len(sl.Values) != 2 || sl.Values[0] != want[0] || sl.Values[1] != want[1] {
			t.Fatalf("vds %d values = %v, want %v", i, sl.Values, want)
		}
	}
	// 交替切换选中并读取，验证各自形状与成员互不串数据。
	app.Select(ids[1])
	info, err := app.NodeInfo(app.nodes[ids[1]])
	if err != nil || info.Shape[0] != 3 || info.Shape[1] != 1 {
		t.Fatalf("info = %+v err = %v", info, err)
	}
	sl, _ := rd.ReadSlice(app.nodes[ids[1]], []uint64{0, 0}, []uint64{2, 1})
	if sl.Values[0] != 11 {
		t.Fatalf("switch back values = %v", sl.Values)
	}
}

func TestVirtualNodeCloseMenu(t *testing.T) {
	app, ids, _ := multiVirtualApp(t)
	other := ids[1]
	// 关闭一个虚拟节点不应影响另一个虚拟数据集与普通数据集。
	app.Select(ids[0])
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Text(c, "V").ContextMenu(func(m *ui.Menu) { app.virtualMenu(m, ids[0]) })
	}, 300, 200)
	if err := tt.RightClick("V"); err != nil {
		t.Fatalf("RightClick V: %v", err)
	}
	menu := tt.Menu()
	found := false
	for _, item := range menu {
		if strings.Contains(item, "关闭虚拟数据集") {
			found = true
		}
	}
	if !found {
		t.Fatalf("menu = %v", menu)
	}
	if err := tt.ChooseMenuItem("关闭虚拟数据集"); err != nil {
		t.Fatalf("ChooseMenuItem 关闭虚拟数据集: %v", err)
	}
	tt.Frame()
	if len(app.virtual) != 1 || app.nodes[ids[0]] != nil {
		t.Fatal("close failed")
	}
	if app.virtual[other] == nil || app.nodes[other] == nil {
		t.Fatal("other virtual dataset affected")
	}
	if kids := app.children(app.roots[0]); len(kids) != 1 || kids[0] != other {
		t.Fatalf("tree kids after close = %v", kids)
	}
	sl, err := app.reader().ReadSlice(app.nodes[other], []uint64{0, 0}, []uint64{2, 1})
	if err != nil || sl.Values[0] != 11 {
		t.Fatalf("other values = %v err = %v", sl, err)
	}
}

func TestDialogDuplicateNameAcrossAllNodes(t *testing.T) {
	app, _, _ := multiVirtualApp(t)
	src := newFake()
	group := src.addGroup(src.root, "Group")
	dataset := src.addDataset(src.root, "Dataset")
	app.nodes[group.ID] = group
	app.nodes[dataset.ID] = dataset
	for _, name := range []string{"VA", "VB", "Group", "Dataset"} {
		s := NewVirtualDialogState([]VirtualMember{
			{Info: numericInfo(1, []uint64{2}, 4, false)},
			{Info: numericInfo(1, []uint64{2}, 4, false)},
		})
		s.Name = name
		s.Recompute(app)
		if s.CanCreate() || !strings.Contains(s.Err, "已存在") {
			t.Fatalf("name %q state = %+v", name, s)
		}
	}
	s := NewVirtualDialogState([]VirtualMember{
		{Info: numericInfo(1, []uint64{2}, 4, false)},
		{Info: numericInfo(1, []uint64{2}, 4, false)},
	})
	s.Name = "Fresh"
	s.Recompute(app)
	if !s.CanCreate() || s.Exists {
		t.Fatalf("fresh state = %+v", s)
	}
}
