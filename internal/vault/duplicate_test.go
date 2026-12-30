package vault

import (
	"os"
	"path/filepath"
	"testing"
)

// 两套应用数据叠在一起时，同一个文件会有两份索引：不能因此改文件名，也不能丢内容。
func TestTwoIndexesForOneFile(t *testing.T) {
	dir, data, other := t.TempDir(), t.TempDir(), t.TempDir()
	v := open(t, dir, data)
	put(t, v, "周报.md", "旧")
	put(t, v, "空.md", "")
	scan(t, v)
	open(t, dir, other) // 另一套数据，编号不同
	put(t, v, "周报.md", "新的内容")
	scan(t, v)
	files, _ := os.ReadDir(filepath.Join(other, "index"))
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(other, "index", f.Name()))
		if err := os.WriteFile(filepath.Join(data, "index", f.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		v = open(t, dir, data)
		scan(t, v)
		if len(v.recs) != 2 || disk(t, v, "周报.md") != "新的内容" || byPath(v, "周报.md").Text != "新的内容" || !gone(v, "周报 2.md") || !gone(v, "空 2.md") || !gone(v, ".trash") {
			t.Fatal("同一个文件被当成了两篇", len(v.recs))
		}
	}
}

func TestEmptyTrashGoesOn(t *testing.T) {
	v := fresh(t)
	for _, p := range []string{"a.md", "b.md", "c.md"} {
		put(t, v, p, "内容 "+p)
	}
	scan(t, v)
	var ids []string
	for id, r := range v.recs {
		ids = append(ids, id)
		if err := v.snapshot(r.Note, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		if err := v.Trash(id); err != nil {
			t.Fatal(err)
		}
	}
	// 其中一个删不掉：它的位置上是一个非空文件夹
	bad := v.abs(v.recs[ids[0]].Disk)
	os.Remove(bad)
	os.MkdirAll(filepath.Join(bad, "x"), 0o755)
	if v.EmptyTrash() == nil || len(v.recs) != 1 {
		t.Fatal("一个失败时，其余的也应清空", len(v.recs))
	}
	os.Remove(filepath.Join(bad, "x"))
	if err := v.EmptyTrash(); err != nil || len(v.recs) != 0 {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(v.data, "history")); len(left) != 0 {
		t.Fatal("历史没有清掉")
	}
}
