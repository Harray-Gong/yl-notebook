package note

import (
	"slices"
	"strings"
	"testing"
)

func TestConflictPath(t *testing.T) {
	p := ConflictPath("a/t.md", Sum([]byte("x")))
	if !strings.HasPrefix(p, "a/t (冲突副本 ") || !strings.HasSuffix(p, ").md") || !(&Note{Path: p}).Conflict() || (&Note{Path: "a/t.md"}).Conflict() {
		t.Fatal(p)
	}
}

func TestFrontmatter(t *testing.T) {
	src := "---\naliases: [网关]   # 注释\ntags:\n  - go\n  - 架构\ncssclass: wide\n---\n\n正文 #行内 `#代码`\n"
	front, body := Split(src)
	if front+body != src || !strings.HasPrefix(body, "\n正文") {
		t.Fatalf("%q %q", front, body)
	}
	m := ReadMeta(front)
	if !slices.Equal(m.Tags, []string{"go", "架构"}) || m.Pinned {
		t.Fatalf("%+v", m)
	}
	if WriteMeta(front, m) != front {
		t.Fatal("没有变化时不应改写")
	}
	m.Pinned, m.Tags = true, []string{"go", "新 标签"}
	out := WriteMeta(front, m)
	for _, want := range []string{"aliases: [网关]", "# 注释", "cssclass: wide", "pinned: true", "- 新-标签"} {
		if !strings.Contains(out, want) {
			t.Errorf("缺少 %q：\n%s", want, out)
		}
	}
	if got := ReadMeta(out); !got.Pinned || len(got.Tags) != 2 {
		t.Fatalf("%+v", got)
	}
	if f := WriteMeta(WriteMeta("", Meta{Pinned: true}), Meta{}); f != "" {
		t.Fatalf("%q", f)
	}
	for _, s := range []string{"", "---", "---\n", "--- \nx", "---\n[坏: yaml\n---\n正文", "正文\n---\na: 1\n---\n", "---\n- 列表\n---\n"} {
		if f, b := Split(s); f != "" || b != s {
			t.Errorf("%q 被误认为有属性", s)
		}
	}
	crlf := "---\r\ntags: a, b\r\n---\r\n正文\r\n"
	f, b := Split(crlf)
	if f+b != crlf || len(ReadMeta(f).Tags) != 2 {
		t.Fatalf("%q %q", f, b)
	}
	if w := WriteMeta(f, Meta{Pinned: true, Tags: []string{"a", "b"}}); strings.Count(w, "\n") != strings.Count(w, "\r\n") {
		t.Fatalf("换行混用 %q", w)
	}
	if got := InlineTags("#a 1#b # 标题\n#项目/甲 #123 `#c`\n```\n#d\n```"); !slices.Equal(got, []string{"a", "项目/甲"}) {
		t.Fatal(got)
	}
}
