package view

import (
	"errors"
	"testing"

	libhdf5 "github.com/scigolib/hdf5"
	h5 "gohdfview/internal/hdf5"
)

func numericInfo(rank int, shape []uint64, size uint64, isFloat bool) *h5.DatasetInfo {
	class := libhdf5.ClassInteger
	if isFloat {
		class = libhdf5.ClassFloat
	}
	d := h5.DatatypeInfo{Class: class, Size: size}
	return &h5.DatasetInfo{Rank: rank, Shape: shape, MaxShape: shape, Datatype: d}
}
func TestValidateVirtualMembers(t *testing.T) {
	m1 := VirtualMember{Info: numericInfo(1, []uint64{10}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{20}, 8, true)}
	shape, dt, err := validateVirtualMembers([]VirtualMember{m1, m2}, 0)
	if err != nil {
		t.Fatalf("valid: %v", err)
	}
	if len(shape) != 1 || shape[0] != 30 {
		t.Fatalf("shape = %v", shape)
	}
	if !dt.IsFloat() || dt.Size != 8 {
		t.Fatalf("dt = %+v", dt)
	}
	if _, _, err := validateVirtualMembers([]VirtualMember{m1}, 0); !errors.Is(err, errVDSAtLeastTwo) {
		t.Fatalf("single: %v", err)
	}
	if _, _, err := validateVirtualMembers([]VirtualMember{m1, m2}, 1); !errors.Is(err, errVDSAxis) {
		t.Fatalf("axis: %v", err)
	}
	m3 := VirtualMember{Info: numericInfo(2, []uint64{10, 5}, 4, false)}
	if _, _, err := validateVirtualMembers([]VirtualMember{m1, m3}, 0); !errors.Is(err, errVDSRank) {
		t.Fatalf("rank: %v", err)
	}
	m4 := VirtualMember{Info: numericInfo(1, []uint64{10}, 4, false)}
	m4.Info.Datatype.Class = 5
	if _, _, err := validateVirtualMembers([]VirtualMember{m1, m4}, 0); !errors.Is(err, errVDSType) {
		t.Fatalf("type: %v", err)
	}
}

func TestValidateVirtualMembersDims(t *testing.T) {
	a := VirtualMember{Info: numericInfo(2, []uint64{10, 5}, 4, true)}
	b := VirtualMember{Info: numericInfo(2, []uint64{10, 6}, 4, true)}
	if _, _, err := validateVirtualMembers([]VirtualMember{a, b}, 0); !errors.Is(err, errVDSDims) {
		t.Fatalf("non-axis dims: %v", err)
	}
	_, dt, err := validateVirtualMembers([]VirtualMember{a, b}, 1)
	if err != nil {
		t.Fatalf("axis 1 should be valid: %v", err)
	}
	if !dt.IsFloat() {
		t.Fatalf("dt should be float")
	}
}

func TestNewVirtualDataset(t *testing.T) {
	m1 := VirtualMember{Info: numericInfo(1, []uint64{3}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{5}, 4, false)}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 7)
	if err != nil {
		t.Fatal(err)
	}
	if v.Shape[0] != 8 || v.Node.Kind != h5.KindDataset || v.Node.ID.File != virtualNodeFile {
		t.Fatalf("v = %+v node=%+v", v, v.Node)
	}
	info, err := v.Info(v.Node)
	if err != nil || info.ElemCount != 8 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if _, err := NewVirtualDataset("", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 0); !errors.Is(err, errVDSName) {
		t.Fatalf("empty name: %v", err)
	}
}

func TestMemberAt(t *testing.T) {
	m1 := VirtualMember{Info: numericInfo(1, []uint64{3}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{5}, 4, false)}
	m3 := VirtualMember{Info: numericInfo(1, []uint64{2}, 4, false)}
	v, err := NewVirtualDataset("V", []VirtualMember{m1, m2, m3}, 0, h5.DatatypeInfo{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ c uint64; k int; inner uint64 }{
		{0, 0, 0}, {2, 0, 2}, {3, 1, 0}, {7, 1, 4}, {8, 2, 0}, {9, 2, 1},
	}
	for _, tc := range cases {
		k, inner := v.memberAt(tc.c)
		if k != tc.k || inner != tc.inner {
			t.Fatalf("memberAt(%d) = (%d,%d), want (%d,%d)", tc.c, k, inner, tc.k, tc.inner)
		}
	}
	if k, _ := v.memberAt(10); k != -1 {
		t.Fatalf("out of range memberAt = %d", k)
	}
}

func TestSplitSegments(t *testing.T) {
	m1 := VirtualMember{Info: numericInfo(1, []uint64{3}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{5}, 4, false)}
	m3 := VirtualMember{Info: numericInfo(1, []uint64{2}, 4, false)}
	v, _ := NewVirtualDataset("V", []VirtualMember{m1, m2, m3}, 0, h5.DatatypeInfo{}, 0)
	segs, err := v.splitSegments([]uint64{1}, []uint64{8})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ k int; inner, n uint64 }{{0, 1, 2}, {1, 0, 5}, {2, 0, 1}}
	if len(segs) != len(want) {
		t.Fatalf("segs = %d", len(segs))
	}
	for i, seg := range segs {
		if seg.member != want[i].k || seg.start[0] != want[i].inner || seg.count[0] != want[i].n {
			t.Fatalf("seg%d = %+v", i, seg)
		}
	}
	if _, err := v.splitSegments([]uint64{9}, []uint64{2}); !errors.Is(err, h5.ErrOutOfBounds) {
		t.Fatalf("oob: %v", err)
	}
}

func TestSplitSegmentsLarge(t *testing.T) {
	big := uint64(h5.DefaultReadLimit/8 + 10)
	m1 := VirtualMember{Info: numericInfo(1, []uint64{big}, 8, true)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{10}, 8, true)}
	v, _ := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 0)
	segs, err := v.splitSegments([]uint64{0}, []uint64{big + 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) < 3 {
		t.Fatalf("expected multiple segments, got %d", len(segs))
	}
	total := uint64(0)
	for _, seg := range segs {
		if seg.count[0] > h5.DefaultReadLimit/8 {
			t.Fatalf("segment %d too large: %d", seg.member, seg.count[0])
		}
		total += seg.count[0]
	}
	if total != big+10 {
		t.Fatalf("total = %d", total)
	}
}

func TestInvalidatedVirtualDataset(t *testing.T) {
	m1 := VirtualMember{Info: numericInfo(1, []uint64{3}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{5}, 4, false)}
	v, _ := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 0)
	v.Invalidated = true
	if _, err := v.Info(v.Node); !errors.Is(err, h5.ErrClosed) {
		t.Fatalf("info: %v", err)
	}
	if _, err := v.ReadSlice(v.Node, []uint64{0}, []uint64{1}); !errors.Is(err, h5.ErrClosed) {
		t.Fatalf("readslice: %v", err)
	}
	if _, err := v.ReadStrided(v.Node, 0, 0, 1, 1, 1, 1); !errors.Is(err, h5.ErrClosed) {
		t.Fatalf("readstrided: %v", err)
	}
}

func TestRegisterRemoveVirtualDataset(t *testing.T) {
	app := NewApp()
	src := newFake()
	root := src.root
	app.nodes[root.ID] = root
	app.roots = []h5.NodeID{root.ID}
	app.loaded[root.ID] = true
	m1 := VirtualMember{Info: numericInfo(1, []uint64{3}, 4, false)}
	m2 := VirtualMember{Info: numericInfo(1, []uint64{5}, 4, false)}
	v, _ := NewVirtualDataset("V", []VirtualMember{m1, m2}, 0, h5.DatatypeInfo{}, 0)
	if err := RegisterVirtualDataset(app, v); err != nil {
		t.Fatal(err)
	}
	if len(app.virtual) != 1 || app.nodes[v.Node.ID] != v.Node {
		t.Fatal("registration failed")
	}
	if got := app.children(root.ID); len(got) != 1 || got[0] != v.Node.ID {
		t.Fatalf("children = %v", got)
	}
	app.Select(v.Node.ID)
	info, err := app.info(v.Node)
	if err != nil || info.Shape[0] != 8 {
		t.Fatalf("app.info = %+v err=%v", info, err)
	}
	RemoveVirtualDataset(app, v.Node.ID)
	if len(app.virtual) != 0 || app.Selected != nil {
		t.Fatal("removal failed")
	}
}