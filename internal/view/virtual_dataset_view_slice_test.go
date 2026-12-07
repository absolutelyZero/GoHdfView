package view

import (
	"reflect"
	"testing"

	libhdf5 "github.com/scigolib/hdf5"
	h5 "gohdfview/internal/hdf5"
)

// buildSliceTransposeVirtualApp 建两个「源 4×4 先切片 2×3、再转置为 3×2」的成员，
// 沿轴 0 拼成最终 6×2 的虚拟数据集并注册到 App。
func buildSliceTransposeVirtualApp(t *testing.T) (*App, *h5.Node) {
	t.Helper()
	app := NewApp()
	src := newFake()
	app.nodes[src.root.ID] = src.root
	app.roots = []h5.NodeID{src.root.ID}
	app.loaded[src.root.ID] = true
	dt := h5.DatatypeInfo{Class: libhdf5.ClassFloat, Size: 8}
	shape := []uint64{4, 4}
	i1 := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: dt}
	i2 := &h5.DatasetInfo{Rank: 2, Shape: shape, MaxShape: shape, Datatype: dt}
	sl := []AxisSlice{{Start: 0, Count: 2}, {Start: 1, Count: 3}}
	m1 := VirtualMember{Info: i1, Slice: append([]AxisSlice(nil), sl...), Transpose: true}
	m2 := VirtualMember{Info: i2, Slice: append([]AxisSlice(nil), sl...), Transpose: true}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, dt, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterVirtualDataset(app, v); err != nil {
		t.Fatal(err)
	}
	app.Select(v.Node.ID)
	return app, v.Node
}

func TestVirtualSliceTransposeViewLayouts(t *testing.T) {
	app, node := buildSliceTransposeVirtualApp(t)
	info, err := app.info(node)
	if err != nil || len(info.Shape) != 2 || info.Shape[0] != 6 || info.Shape[1] != 2 {
		t.Fatalf("info = %+v err = %v", info, err)
	}
	l := app.Layout()
	if !l.OK || l.Rows != 6 || l.Cols != 2 || l.Kind != readNumeric ||
		!reflect.DeepEqual(l.Dims, []uint64{6, 2}) {
		t.Fatalf("table layout = %+v", l)
	}
	img := app.ImageLayoutFor()
	if !img.OK || img.Rows != 6 || img.Cols != 2 {
		t.Fatalf("image layout = %+v", img)
	}
}

func TestVirtualSliceTransposeLocateUsesFinalShape(t *testing.T) {
	app, _ := buildSliceTransposeVirtualApp(t)
	l := app.Layout()
	// 最终形状 6×2，坐标 (5,1) 应落在第 0 行页、第 0 列页，并固定前导维为空（二维）。
	coords, err := ParseCoords("5,1", l.Rank)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Locate(l, coords); err != nil {
		t.Fatal(err)
	}
	if app.Table.RowPage != 0 || app.Table.ColPage != 0 {
		t.Fatalf("pages = %d/%d", app.Table.RowPage, app.Table.ColPage)
	}
	if err := app.Locate(l, []uint64{6, 0}); err == nil {
		t.Fatal("out-of-range coordinate should fail")
	}
}

func TestVirtualSliceTransposeCSVExportShape(t *testing.T) {
	app, node := buildSliceTransposeVirtualApp(t)
	v := app.virtual[node.ID]
	// 注入读取：源 4×4 行主序 1..16；切片 0:2,1:3 后转置 → 3×2。
	source := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	v.readMember = func(m *VirtualMember, start, count []uint64) (*h5.Slice, error) {
		out := make([]float64, 0, count[0]*count[1])
		for r := uint64(0); r < count[0]; r++ {
			for c := uint64(0); c < count[1]; c++ {
				out = append(out, source[(start[0]+r)*4+(start[1]+c)])
			}
		}
		return &h5.Slice{Values: out, Shape: append([]uint64(nil), count...)}, nil
	}
	// 整集导出路径与表格分页共用 ReadSlice；断言按最终 6×2 读取，值来自切片后转置的投影。
	all, err := v.ReadSlice(node, []uint64{0, 0}, []uint64{6, 2})
	if err != nil || len(all.Values) != 12 {
		t.Fatalf("all = %v, %v", all.Values, err)
	}
	// 源切片（行 0..1，列 1..3）= [2,3,4, 6,7,8]；转置为 3×2 = [2,6, 3,7, 4,8]，两成员相同。
	want := []float64{2, 6, 3, 7, 4, 8, 2, 6, 3, 7, 4, 8}
	if !reflect.DeepEqual(all.Values, want) {
		t.Fatalf("values = %v, want %v", all.Values, want)
	}
}
