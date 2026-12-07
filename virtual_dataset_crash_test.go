package main

import (
	"testing"

	"gohdfview/internal/hdf5"
	"gohdfview/internal/view"
)

// TestVirtualDatasetCreationDoesNotCrash 复现用户场景：
// 打开真实文件 → 创建虚拟数据集 → 自动选中 → 主窗口每帧渲染。
// 合成节点 doc=nil 曾使检查器/元数据显示路径解引用空句柄而退出。
func TestVirtualDatasetCreationDoesNotCrash(t *testing.T) {
	a, tt := newTester(t)
	openFixture(t, a, tt, "basic.h5")

	st := a.state
	n1, err := st.Document().NodeByPath("/matrix")
	if err != nil {
		t.Fatal(err)
	}
	i1, err := n1.Info()
	if err != nil {
		t.Fatal(err)
	}
	// 同一数据集取两次即可复现创建后选中合成节点的路径，无需秩匹配的新成员。
	v, err := view.NewVirtualDataset("组合", []view.VirtualMember{
		{Node: n1, Info: i1},
		{Node: n1, Info: i1},
	}, 0, h5Datatype(i1), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.RegisterVirtualDataset(st, v); err != nil {
		t.Fatal(err)
	}
	st.Select(v.Node.ID)
	tt.Frame() // 之前在此崩溃

	if !tt.HasText("组合") {
		t.Fatalf("主窗口应显示虚拟数据集，实际 %q", tt.Texts())
	}
	if !tt.HasText("共 ") {
		t.Fatalf("状态栏应显示元素总数，实际 %q", tt.Texts())
	}
}

func h5Datatype(info *hdf5.DatasetInfo) hdf5.DatatypeInfo {
	return info.Datatype
}

