package view

import (
	"errors"
	"reflect"
	"testing"

	libhdf5 "github.com/scigolib/hdf5"
	h5 "gohdfview/internal/hdf5"
)

func sliceInfo(shape []uint64) *h5.DatasetInfo {
	return &h5.DatasetInfo{Rank: len(shape), Shape: append([]uint64(nil), shape...), Datatype: h5.DatatypeInfo{Class: libhdf5.ClassInteger, Size: 4, Signed: true}}
}

func TestMemberProjectedShapeSliceTranspose(t *testing.T) {
	m := VirtualMember{Info: sliceInfo([]uint64{6, 8}), Slice: []AxisSlice{{Start: 1, Count: 4}, {Start: 2, Count: 3}}}
	got, err := memberProjectedShape(&m)
	if err != nil || !reflect.DeepEqual(got, []uint64{4, 3}) {
		t.Fatalf("slice projection = %v, %v", got, err)
	}
	m.Transpose = true
	got, err = memberProjectedShape(&m)
	if err != nil || !reflect.DeepEqual(got, []uint64{3, 4}) {
		t.Fatalf("transpose projection = %v, %v", got, err)
	}
}

func TestValidateVirtualMembersSliceTranspose(t *testing.T) {
	members := []VirtualMember{
		{Info: sliceInfo([]uint64{6, 8}), Slice: []AxisSlice{{Start: 1, Count: 4}, {Start: 2, Count: 3}}},
		{Info: sliceInfo([]uint64{10, 5}), Slice: []AxisSlice{{Start: 0, Count: 4}, {Start: 1, Count: 3}}, Transpose: true},
	}
	// 第一成员投影 4×3；第二成员源 4×3 投影后转置为 3×4，非拼接轴维度不符 → 预期错误。
	if _, _, err := validateVirtualMembers(members, 0); !errors.Is(err, errVDSDims) {
		t.Fatalf("expected dims mismatch, got %v", err)
	}
	// 改为第一成员投影 4×3、第二成员投影 3×4 但拼接轴选 1，则非拼接轴（轴 0）仍不符；
	// 让第二成员源 4×3 不转置、第一成员投影 4×3 方为合法。
	members[1].Transpose = false
	shape, _, err := validateVirtualMembers(members, 0)
	if err != nil || !reflect.DeepEqual(shape, []uint64{8, 3}) {
		t.Fatalf("shape = %v, err = %v", shape, err)
	}
	bad := []VirtualMember{{Info: sliceInfo([]uint64{6, 8}), Slice: []AxisSlice{{Start: 4, Count: 4}}}, {Info: sliceInfo([]uint64{6, 8})}}
	if _, _, err := validateVirtualMembers(bad, 0); !errors.Is(err, errVDSSlice) {
		t.Fatalf("out-of-range slice: %v", err)
	}
	odd := []VirtualMember{{Info: sliceInfo([]uint64{6, 3, 2}), Transpose: true}, {Info: sliceInfo([]uint64{6, 3, 2})}}
	if _, _, err := validateVirtualMembers(odd, 0); !errors.Is(err, errVDSTranspose) {
		t.Fatalf("rank3 transpose: %v", err)
	}
}

func TestMemberSourceRangeInverse(t *testing.T) {
	m := VirtualMember{Info: sliceInfo([]uint64{6, 8}), Slice: []AxisSlice{{Start: 1, Count: 4}, {Start: 2, Count: 3}}, Transpose: true}
	v, _ := NewVirtualDataset("V", []VirtualMember{m, m}, 0, h5.DatatypeInfo{}, 0)
	// 投影形状 3×4；投影行 1..2、列 1..2 → 源行 2..3（切片 start=1 + 投影列）、源列 3..4（start=2 + 投影行）。
	ss, sc := v.memberSourceRange(&m, []uint64{1, 1}, []uint64{2, 2})
	if !reflect.DeepEqual(ss, []uint64{2, 3}) || !reflect.DeepEqual(sc, []uint64{2, 2}) {
		t.Fatalf("inverse = %v / %v", ss, sc)
	}
}

func TestVirtualDatasetSliceTransposeReadSlice(t *testing.T) {
	m1 := VirtualMember{Info: sliceInfo([]uint64{2, 3}), Slice: []AxisSlice{{Start: 0, Count: 2}, {Start: 1, Count: 2}}}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m1}, 0, h5.DatatypeInfo{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	v.readMember = func(m *VirtualMember, start, count []uint64) (*h5.Slice, error) {
		data := []float64{1, 2, 3, 4, 5, 6}
		v0, v1 := start[0], start[1]
		out := make([]float64, 0, count[0]*count[1])
		for r := uint64(0); r < count[0]; r++ {
			for c := uint64(0); c < count[1]; c++ {
				out = append(out, data[(v0+r)*3+(v1+c)])
			}
		}
		return &h5.Slice{Values: out, Shape: append([]uint64(nil), count...)}, nil
	}
	got, err := v.ReadSlice(v.Node, []uint64{0, 0}, []uint64{4, 2})
	if err != nil || !reflect.DeepEqual(got.Values, []float64{2, 3, 5, 6, 2, 3, 5, 6}) {
		t.Fatalf("slice read = %v, %v", got.Values, err)
	}
}

func TestVirtualDatasetTransposeReadSliceAndStrided(t *testing.T) {
	// 两个成员都是「源 2×3 经转置后的投影 3×2」，拼接轴 0 → 最终 6×2。
	data := []float64{1, 2, 3, 4, 5, 6}
	m := VirtualMember{Info: sliceInfo([]uint64{2, 3}), Transpose: true}
	v, err := NewVirtualDataset("V", []VirtualMember{m, m}, 0, h5.DatatypeInfo{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	v.readMember = func(m *VirtualMember, start, count []uint64) (*h5.Slice, error) {
		out := make([]float64, 0, count[0]*count[1])
		for r := uint64(0); r < count[0]; r++ {
			for c := uint64(0); c < count[1]; c++ {
				out = append(out, data[(start[0]+r)*3+(start[1]+c)])
			}
		}
		return &h5.Slice{Values: out, Shape: append([]uint64(nil), count...)}, nil
	}
	v.readMemberStrided = func(m *VirtualMember, rs, cs, rc, cc, rstep, cstep uint64) (*h5.Slice, error) {
		out := make([]float64, 0, rc*cc)
		for i := uint64(0); i < rc; i++ {
			for j := uint64(0); j < cc; j++ {
				out = append(out, data[(rs+i*rstep)*3+(cs+j*cstep)])
			}
		}
		return &h5.Slice{Values: out}, nil
	}
	got, err := v.ReadSlice(v.Node, []uint64{0, 0}, []uint64{6, 2})
	// 投影（转置后）行主序：1,4,2,5,3,6，两个成员相同。
	if err != nil || !reflect.DeepEqual(got.Values, []float64{1, 4, 2, 5, 3, 6, 1, 4, 2, 5, 3, 6}) {
		t.Fatalf("transpose read = %v, %v", got.Values, err)
	}
	st, err := v.ReadStrided(v.Node, 1, 0, 2, 2, 1, 1)
	if err != nil || !reflect.DeepEqual(st.Values, []float64{2, 5, 3, 6}) {
		t.Fatalf("strided = %v, %v", st.Values, err)
	}
}

func TestDialogRecomputeSliceTranspose(t *testing.T) {
	members := []VirtualMember{
		{Info: sliceInfo([]uint64{2, 3}), SliceText: "0:2,1:2"},
		{Info: sliceInfo([]uint64{4, 2}), SliceText: "1:2,0:2", Transpose: true},
	}
	s := NewVirtualDialogState(members)
	s.Recompute(nil)
	if s.Err != "" {
		t.Fatalf("recompute: %s", s.Err)
	}
	if s.Shape == "" || s.ProjectedShapes == "" || s.BaseShapes == "" {
		t.Fatalf("previews = %q / %q / %q", s.Shape, s.ProjectedShapes, s.BaseShapes)
	}
	bad := NewVirtualDialogState([]VirtualMember{
		{Info: sliceInfo([]uint64{2, 3}), SliceText: "0:2"},
		{Info: sliceInfo([]uint64{2, 3})},
	})
	bad.Recompute(nil)
	if bad.Err == "" {
		t.Fatal("expected slice-text error")
	}
}
