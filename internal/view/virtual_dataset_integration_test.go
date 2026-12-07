package view

import (
	"strings"
	"testing"

	libhdf5 "github.com/scigolib/hdf5"
	h5 "gohdfview/internal/hdf5"
)

// memReader 用内存切片模拟 Reader，供视图集成测试使用。
type memReader struct {
	info    *h5.DatasetInfo
	values  []float64
	strings *h5.Strings
	comp    *h5.Compound
}

func (r *memReader) ReadSlice(n *h5.Node, start, count []uint64) (*h5.Slice, error) {
	if r.info == nil {
		return nil, h5.ErrNotFound
	}
	shape := r.info.Shape
	if len(start) == 0 || len(count) == 0 {
		start, count = make([]uint64, len(shape)), make([]uint64, len(shape))
		for i, d := range shape {
			if i == len(shape)-1 {
				count[i] = d
			} else {
				count[i] = 1
			}
		}
	}
	total := uint64(1)
	for _, c := range count {
		total *= c
	}
	vals := make([]float64, 0, total)
	for k := uint64(0); k < total; k++ {
		rem := k
		idx := uint64(0)
		stride := uint64(1)
		for i := len(shape) - 1; i >= 0; i-- {
			coord := start[i] + rem%count[i]
			rem /= count[i]
			idx += coord * stride
			stride *= shape[i]
		}
		if idx < uint64(len(r.values)) {
			vals = append(vals, r.values[idx])
		} else {
			vals = append(vals, 0)
		}
	}
	return &h5.Slice{Start: start, Count: count, Shape: shape, Values: vals}, nil
}
func (r *memReader) ReadStrings(*h5.Node) (*h5.Strings, error) { return r.strings, nil }
func (r *memReader) ReadCompound(*h5.Node) (*h5.Compound, error) { return r.comp, nil }
func (r *memReader) ReadStrided(n *h5.Node, rs, cs, rc, cc, rstride, cstride uint64) (*h5.Slice, error) {
	vals := make([]float64, 0, rc*cc)
	for i := uint64(0); i < rc; i++ {
		for j := uint64(0); j < cc; j++ {
			idx := (rs+i*rstride)*r.info.Shape[1] + cs + j*cstride
			if idx < uint64(len(r.values)) {
				vals = append(vals, r.values[idx])
			} else {
				vals = append(vals, 0)
			}
		}
	}
	return &h5.Slice{Values: vals}, nil
}

// buildVirtualApp 建一个持有两成员虚拟数据集的 App，并返回虚拟节点。
func buildVirtualApp(t *testing.T) (*App, *h5.Node) {
	t.Helper()
	app := NewApp()
	src := newFake()
	root := src.root
	app.nodes[root.ID] = root
	app.roots = []h5.NodeID{root.ID}
	app.loaded[root.ID] = true
	dt := h5.DatatypeInfo{Class: libhdf5.ClassFloat, Size: 8}
	shape := []uint64{4, 4}
	i1 := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: dt}
	i2 := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: dt}
	m1 := VirtualMember{Info: i1}
	m2 := VirtualMember{Info: i2}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, dt, -1)
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterVirtualDataset(app, v); err != nil {
		t.Fatal(err)
	}
	app.Select(v.Node.ID)
	return app, v.Node
}

func TestVirtualDatasetInfoAndLayout(t *testing.T) {
	app, node := buildVirtualApp(t)
	info, err := app.info(node)
	if err != nil || info.Rank != 2 || info.Shape[0] != 8 || info.Shape[1] != 4 {
		t.Fatalf("info = %+v err = %v", info, err)
	}
	l := app.Layout()
	if !l.OK || l.Rows != 8 || l.Cols != 4 || l.Kind != readNumeric {
		t.Fatalf("layout = %+v", l)
	}
	img := app.ImageLayoutFor()
	if !img.OK || img.Rows != 8 || img.Cols != 4 {
		t.Fatalf("image layout = %+v", img)
	}
}

func TestVirtualDatasetImageAndCSVPaths(t *testing.T) {
	app, node := buildVirtualApp(t)
	v := app.virtual[node.ID]
	shape := []uint64{4, 4}
	i1 := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: v.Datatype}
	i2 := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: v.Datatype}
	vals1 := make([]float64, 16)
	vals2 := make([]float64, 16)
	for i := range vals1 {
		vals1[i] = float64(i + 1)
		vals2[i] = float64(i + 17)
	}
	v.Members[0].Node = &h5.Node{ID: h5.NodeID{File: "mem1", Kind: h5.KindDataset, Path: "/a"}, Name: "a", Path: "/a", Kind: h5.KindDataset}
	v.Members[1].Node = &h5.Node{ID: h5.NodeID{File: "mem2", Kind: h5.KindDataset, Path: "/b"}, Name: "b", Path: "/b", Kind: h5.KindDataset}
	readers := []*memReader{
		{info: i1, values: vals1},
		{info: i2, values: vals2},
	}
	v.readMember = func(m *VirtualMember, start, count []uint64) (*h5.Slice, error) {
		idx := 0
		if m.Node.Path == "/b" {
			idx = 1
		}
		return readers[idx].ReadSlice(m.Node, start, count)
	}
	v.readMemberStrided = func(m *VirtualMember, rs, cs, rc, cc, rstride, cstride uint64) (*h5.Slice, error) {
		idx := 0
		if m.Node.Path == "/b" {
			idx = 1
		}
		return readers[idx].ReadStrided(m.Node, rs, cs, rc, cc, rstride, cstride)
	}

	// 图像路径：ReadStrided 跨成员抽稀，行 0/2 来自成员 1，行 4/6 来自成员 2。
	sl, err := v.ReadStrided(node, 0, 0, 4, 4, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{1, 2, 3, 4, 9, 10, 11, 12, 17, 18, 19, 20, 25, 26, 27, 28}
	if len(sl.Values) != len(want) {
		t.Fatalf("len = %d", len(sl.Values))
	}
	for i := range want {
		if sl.Values[i] != want[i] {
			t.Fatalf("value[%d] = %v, want %v", i, sl.Values[i], want[i])
		}
	}

	// CSV/表格路径：整集读取连续无空洞。
	all, err := v.ReadSlice(node, []uint64{0, 0}, []uint64{8, 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Values) != 32 {
		t.Fatalf("all values = %d", len(all.Values))
	}
	for i := 0; i < 32; i++ {
		if all.Values[i] != float64(i+1) {
			t.Fatalf("all[%d] = %v, want %v", i, all.Values[i], float64(i+1))
		}
	}
	// 跨成员边界页。
	page, err := v.ReadSlice(node, []uint64{3, 1}, []uint64{3, 2})
	if err != nil {
		t.Fatal(err)
	}
	wantPage := []float64{14, 15, 18, 19, 22, 23}
	if len(page.Values) != len(wantPage) {
		t.Fatalf("page len = %d", len(page.Values))
	}
	for i := range wantPage {
		if page.Values[i] != wantPage[i] {
			t.Fatalf("page[%d] = %v, want %v", i, page.Values[i], wantPage[i])
		}
	}
}

func TestVirtualDatasetCSVSliceMapping(t *testing.T) {
	// 校验 splitSegments 在二维情形下把跨成员行页切成连续段。
	m1 := VirtualMember{Info: numericInfo(2, []uint64{4, 4}, 8, true)}
	m2 := VirtualMember{Info: numericInfo(2, []uint64{4, 4}, 8, true)}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := v.splitSegments([]uint64{3, 1}, []uint64{3, 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("segments = %d", len(segs))
	}
	if segs[0].member != 0 || segs[0].start[0] != 3 || segs[0].count[0] != 1 ||
		segs[1].member != 1 || segs[1].start[0] != 0 || segs[1].count[0] != 2 {
		t.Fatalf("segs = %+v", segs)
	}
}

func TestVirtualDialogRecomputeAndCreate(t *testing.T) {
	app, _ := buildVirtualApp(t)
	ClearVirtualSelection()
	m1 := VirtualMember{Info: numericInfo(1, []uint64{10}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{20}, 8, true)}
	s := NewVirtualDialogState([]VirtualMember{m1, m2})
	s.Recompute(app)
	if !s.CanCreate() || s.Shape != "[30]" {
		t.Fatalf("state = %+v", s)
	}
	s.Name = ""
	s.Recompute(app)
	if s.CanCreate() || !strings.Contains(s.Err, "名称") {
		t.Fatalf("empty name state = %+v", s)
	}
	s.Name = "V" // 与已注册虚拟数据集重名
	s.Recompute(app)
	if s.CanCreate() || !strings.Contains(s.Err, "已存在") {
		t.Fatalf("duplicate state = %+v", s)
	}
	s.Name = "V2"
	s.FillText = "abc"
	s.Recompute(app)
	if s.CanCreate() || !strings.Contains(s.Err, "填充值") {
		t.Fatalf("fill state = %+v", s)
	}
	s.FillText = "-1"
	s.Recompute(app)
	if !s.CanCreate() {
		t.Fatalf("valid state = %+v", s)
	}
}

func TestVirtualMultiSelection(t *testing.T) {
	app := NewApp()
	src := newFake()
	d1 := src.addDataset(src.root, "a")
	d2 := src.addDataset(src.root, "b")
	d3 := src.addDataset(src.root, "c")
	if err := app.SetSource(src); err != nil {
		t.Fatal(err)
	}
	app.nodes[d1.ID], app.nodes[d2.ID], app.nodes[d3.ID] = d1, d2, d3
	info := numericInfo(1, []uint64{10}, 4, false)
	app.testInfo = map[h5.NodeID]*h5.DatasetInfo{
		d1.ID: info, d2.ID: info, d3.ID: info,
	}
	ClearVirtualSelection()
	if canCreateVirtual(app) {
		t.Fatal("empty selection should not enable create")
	}
	ToggleVirtualSelected(app, d1.ID)
	ToggleVirtualSelected(app, d2.ID)
	if !canCreateVirtual(app) {
		t.Fatal("two selected datasets should enable create")
	}
	members := selectedVirtualMembers(app)
	if len(members) != 2 || members[0].Node.Path != "/a" || members[1].Node.Path != "/b" {
		t.Fatalf("members = %+v", members)
	}
	ToggleVirtualSelected(app, d3.ID)
	if len(selectedVirtualMembers(app)) != 3 {
		t.Fatal("third dataset not added")
	}
	ToggleVirtualSelected(app, d1.ID)
	if len(selectedVirtualMembers(app)) != 2 {
		t.Fatal("dataset not removed")
	}
	ClearVirtualSelection()
	if len(selectedVirtualMembers(app)) != 0 {
		t.Fatal("clear failed")
	}
}

func TestVirtualDatasetLifecycleOnRemoveRoot(t *testing.T) {
	app, node := buildVirtualApp(t)
	// 给成员节点挂上所属文件，模拟跨文件虚拟数据集。
	v := app.virtual[node.ID]
	v.Members[0].Node = &h5.Node{ID: h5.NodeID{File: "other.h5", Kind: h5.KindDataset, Path: "/a"}, Name: "a", Path: "/a", Kind: h5.KindDataset}
	if got := RemoveVirtualDatasetsForFile(app, "other.h5"); len(got) != 1 || got[0] != node.ID {
		t.Fatalf("removed = %v", got)
	}
	if len(app.virtual) != 0 || app.nodes[node.ID] != nil {
		t.Fatal("virtual dataset not removed")
	}
}