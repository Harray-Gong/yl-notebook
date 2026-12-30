package vault

import (
	"embed"
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ylnotebook/internal/note"
)

// 模板是仓库里“模板”文件夹中的普通笔记，与 Obsidian 的“模板”功能通用。
// 这个文件夹不存在时使用内置模板；用户第一次管理模板时，内置模板写成文件，之后全部由用户决定。

//go:embed templates/*.md
var builtin embed.FS

const builtinID = "builtin:"

type Template struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func builtins() []Template {
	files, _ := builtin.ReadDir("templates")
	var out []Template
	for _, f := range files {
		_, name, _ := strings.Cut(strings.TrimSuffix(f.Name(), ".md"), "-") // 前面的数字只用于排序
		out = append(out, Template{builtinID + f.Name(), name})
	}
	return out
}

func builtinText(id string) (string, error) {
	b, err := builtin.ReadFile("templates/" + strings.TrimPrefix(id, builtinID))
	return lf(string(b)), err
}

// templateFolder 遵循 Obsidian 的模板文件夹设置，没有设置时用“模板”。
func (v *Vault) templateFolder() string {
	var cfg struct {
		Folder string `json:"folder"`
	}
	readJSON(filepath.Join(v.dir, ".obsidian", "templates.json"), &cfg)
	if p := strings.Trim(cfg.Folder, "/ "); p != "" && Syncable(p) {
		return p
	}
	return "模板"
}

func (v *Vault) TemplateFolder() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.templateFolder()
}

// InFolder 判断路径是否在文件夹里，或就是这个文件夹。
func InFolder(p, dir string) bool { return Key(p) == Key(dir) || inside(Key(p), Key(dir)) }

func (v *Vault) hasTemplates() bool {
	st, err := os.Stat(v.abs(v.templateFolder()))
	return err == nil && st.IsDir()
}

// Templates 列出可用的模板。
func (v *Vault) Templates() []Template {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.hasTemplates() {
		return builtins()
	}
	dir := v.templateFolder()
	out := []Template{}
	for id, r := range v.recs {
		if n := r.Note; !n.Trashed && n.Blob == "" && InFolder(n.Folder(), dir) {
			out = append(out, Template{id, n.Title()})
		}
	}
	order := map[string]int{}
	for i, t := range builtins() {
		order[t.Name] = i - 100 // 内置的几个保持固定顺序，自己建的排在后面
	}
	slices.SortFunc(out, func(a, b Template) int {
		if d := order[a.Name] - order[b.Name]; d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// OpenTemplates 准备好模板文件夹供用户编辑，返回它的路径。
func (v *Vault) OpenTemplates() (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	dir := v.templateFolder()
	if v.hasTemplates() {
		return dir, nil
	}
	for _, t := range builtins() {
		text, err := builtinText(t.ID)
		if err == nil {
			_, err = v.create(Edit{Title: t.Name, Body: text, Notebook: dir})
		}
		if err != nil {
			return "", err
		}
	}
	return dir, nil
}

// NewFromTemplate 用模板新建笔记。模板里的属性一并带上，变量换成实际内容；e.Body 不使用。
func (v *Vault) NewFromTemplate(id string, e Edit) (*note.Note, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var text string
	if strings.HasPrefix(id, builtinID) {
		t, err := builtinText(id)
		if err != nil {
			return nil, errors.New("模板不存在")
		}
		text = t
	} else {
		r, err := v.isNote(id)
		if err != nil {
			return nil, errors.New("模板不存在")
		}
		text = r.Note.Text
	}
	front, body := note.Split(fillTemplate(text, SafeName(e.Title, untitled), v.now()))
	e.Tags = append(slices.Clone(note.ReadMeta(front).Tags), e.Tags...)
	e.Body = body
	return v.createWith(front, e)
}

var (
	variable = regexp.MustCompile(`\{\{\s*(title|date|time|monday|friday)\s*(?::([^{}\n]*))?\}\}`)
	dateUnit = regexp.MustCompile(`YYYY|YY|MM|M|DD|D|dddd|HH|H|mm|ss`)
	weekdays = []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
)

// fillTemplate 替换模板变量，写法与 Obsidian 相同，例如 {{date:YYYY-MM-DD}}；monday、friday 是本周的周一和周五。
func fillTemplate(text, title string, now time.Time) string {
	now = now.Local()
	monday := now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	return variable.ReplaceAllStringFunc(text, func(m string) string {
		g := variable.FindStringSubmatch(m)
		at, format := now, "YYYY-MM-DD"
		switch g[1] {
		case "title":
			return title
		case "time":
			format = "HH:mm"
		case "monday":
			at = monday
		case "friday":
			at = monday.AddDate(0, 0, 4)
		}
		if f := strings.TrimSpace(g[2]); f != "" {
			format = f
		}
		return dateUnit.ReplaceAllStringFunc(format, func(u string) string {
			if u == "dddd" {
				return weekdays[at.Weekday()]
			}
			return at.Format(map[string]string{"YYYY": "2006", "YY": "06", "MM": "01", "M": "1", "DD": "02", "D": "2", "HH": "15", "H": "15", "mm": "04", "ss": "05"}[u])
		})
	})
}

func (v *Vault) reserved(path string) error {
	if dir := v.templateFolder(); InFolder(path, dir) {
		return errors.New("“" + pathpkg.Base(dir) + "”是存放模板的文件夹，请在左侧的“模板”里管理，或换个名称")
	}
	return nil
}
