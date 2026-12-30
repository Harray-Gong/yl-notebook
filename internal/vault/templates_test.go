package vault

import (
	"strings"
	"testing"
	"time"
)

func TestTemplates(t *testing.T) {
	v := fresh(t)
	now := time.Date(2026, 12, 27, 9, 5, 0, 0, time.Local) // 星期日
	v.now = func() time.Time { return now }
	list := v.Templates()
	if len(list) != 5 || list[0].Name != "会议纪要" || !gone(v, "模板") {
		t.Fatal("只列出时不应写文件", list)
	}
	n, err := v.NewFromTemplate(list[2].ID, Edit{Title: "周报", Notebook: "工作", Tags: []string{"x"}})
	if err != nil || !strings.Contains(n.Text, "2026-12-21 至 2026-12-25") || strings.Contains(n.Text, "{{") || n.Path != "工作/周报.md" {
		t.Fatal(n, err)
	}
	for _, x := range list {
		if n, _ := v.NewFromTemplate(x.ID, Edit{Title: x.Name}); strings.Contains(n.Text, "{{") {
			t.Fatal(x.Name, "有没替换的变量")
		}
	}

	dir, err := v.OpenTemplates()
	if err != nil || dir != "模板" || gone(v, "模板/会议纪要.md") {
		t.Fatal(err)
	}
	want(t, v, "工作") // 模板文件夹不混进普通文件夹
	if _, err := v.CreateFolder("模板"); err == nil {
		t.Fatal("与模板文件夹重名")
	}
	if _, err := v.MoveFolder("工作", "模板/工作"); err == nil {
		t.Fatal("不能移进模板文件夹")
	}
	put(t, v, "模板/我的.md", "---\naliases: [a]\ntags: [t]\n---\n# {{title}} {{date:YYYY年M月D日 dddd}} {{ time }} {{other}}")
	scan(t, v)
	list = v.Templates()
	if len(list) != 6 || list[0].Name != "会议纪要" || list[5].Name != "我的" {
		t.Fatal(list)
	}
	n, _ = v.NewFromTemplate(list[5].ID, Edit{Title: "新", Tags: []string{"u"}})
	if n.Text != "---\naliases: [a]\ntags:\n  - t\n  - u\n---\n# 新 2026年12月27日 星期日 09:05 {{other}}" {
		t.Fatal(n.Text)
	}
	// 删光之后不会又冒出内置模板
	for _, x := range list {
		v.Trash(x.ID)
	}
	if got := v.Templates(); len(got) != 0 {
		t.Fatal(got)
	}
	// 遵循 Obsidian 的设置
	put(t, v, ".obsidian/templates.json", `{"folder":"Tpl"}`)
	if v.TemplateFolder() != "Tpl" {
		t.Fatal(v.TemplateFolder())
	}
}
