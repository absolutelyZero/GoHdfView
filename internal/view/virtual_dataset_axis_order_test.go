package view

import (
	"testing"

	h5 "gohdfview/internal/hdf5"
)

// TestVirtualDatasetAxis1RowMajorOrder 证明沿列轴（轴 1）拼接时，
// ReadSlice 必须按虚拟数据集的行主序返回，而不是按成员整块追加。
// 表格按 row*cols+col 取元素；按成员追加会让每一"行"显示同一个成员的数据。
func TestVirtualDatasetAxis1RowMajorOrder(t *testing.T) {
	mk := func(path string) VirtualMember {
		return VirtualMember{
			Node: &h5.Node{Path: path, Kind: h5.KindDataset},
			Info: numericInfo(2, []uint64{3, 1}, 4, true),
		}
	}
	members := []VirtualMember{mk("/a"), mk("/b"), mk("/c")}
	base := map[string]float64{"/a": 1, "/b": 4, "/c": 7}
	v, err := NewVirtualDataset("V", members, 1, h5.DatatypeInfo{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	v.readMember = func(m *VirtualMember, ss, sc []uint64) (*h5.Slice, error) {
		b := base[m.Node.Path]
		vals := make([]float64, 0, sc[0]*sc[1])
		for r := ss[0]; r < ss[0]+sc[0]; r++ {
			for c := ss[1]; c < ss[1]+sc[1]; c++ {
				vals = append(vals, b+float64(r))
			}
		}
		return &h5.Slice{Values: vals}, nil
	}
	sl, err := v.ReadSlice(v.Node, []uint64{0, 0}, []uint64{3, 3})
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{1, 4, 7, 2, 5, 8, 3, 6, 9}
	if len(sl.Values) != len(want) {
		t.Fatalf("len=%d want=%d vals=%v", len(sl.Values), len(want), sl.Values)
	}
	for i := range want {
		if sl.Values[i] != want[i] {
			t.Fatalf("axis1 row-major mismatch at %d: got %v want %v (all=%v)", i, sl.Values[i], want[i], sl.Values)
		}
	}
}
