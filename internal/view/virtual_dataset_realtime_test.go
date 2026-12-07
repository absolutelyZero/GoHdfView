package view

import (
	"strings"
	"testing"
)

// TestDialogRealtimeSliceRecompute 回归：修改切片文本后预览必须立即反映切片结果，
// 而不是停留在打开对话框时的整集尺寸。
func TestDialogRealtimeSliceRecompute(t *testing.T) {
	members := []VirtualMember{
		{Info: sliceInfo([]uint64{37, 3057384}), SliceText: ""},
		{Info: sliceInfo([]uint64{37, 3057384}), SliceText: ""},
	}
	s := NewVirtualDialogState(members)
	s.Axis, s.AxisIndex = "1", 1
	// 打开时整集：最终 [37×6114768]
	s.Recompute(nil)
	if !strings.Contains(s.Shape, "6114768") {
		t.Fatalf("initial shape = %q", s.Shape)
	}

	// 模拟用户输入切片（每帧 Recompute 会解析 SliceText）：行取 35 共 1 行，列全取，转置 → 3057384×1
	s.Members[0].SliceText = "35:1,0:3057384"
	s.Members[0].Transpose = true
	s.Members[1].SliceText = "35:1,0:3057384"
	s.Members[1].Transpose = true
	s.Recompute(nil)
	if s.Err != "" {
		t.Fatalf("recompute: %s", s.Err)
	}
	if !strings.Contains(s.ProjectedShapes, "3057384×1") {
		t.Fatalf("projected = %q", s.ProjectedShapes)
	}
	if !strings.Contains(s.Shape, "3057384×2") {
		t.Fatalf("final shape = %q, want 3057384×2", s.Shape)
	}

	// 创建时使用最新解析的 Slice：形状应与预览一致
	v, err := NewVirtualDataset("V", s.Members, s.AxisIndex, s.Members[0].Info.Datatype, 0)
	if err != nil {
		t.Fatalf("NewVirtualDataset: %v", err)
	}
	if len(v.Shape) != 2 || v.Shape[0] != 3057384 || v.Shape[1] != 2 {
		t.Fatalf("created shape = %v, want [3057384 2]", v.Shape)
	}
}
