package vault

import (
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"ylnotebook/internal/fsutil"
	"ylnotebook/internal/note"
)

// writeFile 写入仓库文件。仓库是用户自己的文件夹，沿用普通文件的权限。
func writeFile(p string, b []byte) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(p); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := fsutil.WriteAtomic(p, b); err != nil {
		return err
	}
	return os.Chmod(p, mode)
}

// resolve 按 Obsidian 的规则查找链接目标：完整路径、相对当前笔记的路径，或仓库内任意位置的同名文件。
func (v *Vault) resolve(from *note.Note, link string) *record {
	link, _, _ = strings.Cut(link, "#")
	link = strings.TrimSpace(strings.ReplaceAll(link, `\`, "/"))
	if link == "" {
		return nil
	}
	rel := Key(strings.TrimPrefix(pathpkg.Join(from.Folder(), link), "/"))
	abs := Key(strings.TrimPrefix(pathpkg.Clean(link), "/"))
	var best *record
	rank := func(r *record) (int, int, string) {
		k := Key(r.Note.Path)
		score := 9
		for i, want := range []string{abs, rel} {
			if k == want || k == want+".md" {
				score = min(score, i)
			} else if strings.HasSuffix(k, "/"+want) || strings.HasSuffix(k, "/"+want+".md") {
				score = min(score, 2)
			}
		}
		return score, len(k), k
	}
	for _, r := range v.recs {
		if r.Note.Trashed {
			continue
		}
		s, l, k := rank(r)
		if s == 9 {
			continue
		}
		if best != nil {
			bs, bl, bk := rank(best)
			if slices.Compare([]int{bs, bl}, []int{s, l}) < 0 || (bs == s && bl == l && bk <= k) {
				continue
			}
		}
		best = r
	}
	return best
}

// Resolve 返回链接指向的文件，找不到时为 nil。
func (v *Vault) Resolve(fromID, link string) *note.Note {
	v.mu.Lock()
	defer v.mu.Unlock()
	from, err := v.get(fromID)
	if err != nil {
		return nil
	}
	if r := v.resolve(from.Note, link); r != nil {
		return r.Note.Clone()
	}
	return nil
}

// ReadFile 读取仓库中的一个文件。
func (v *Vault) ReadFile(id string) ([]byte, error) {
	p, err := v.Disk(id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

var wikiLink = regexp.MustCompile(`(\[\[)([^\[\]|#\n]+)([^\[\]\n]*\]\])`)

type linkEdit struct{ id, text string }

// planLinks 在移动文件前计算哪些 [[双链]] 需要跟着更新。moves 是文件 ID -> 新路径。
func (v *Vault) planLinks(moves map[string]string) []linkEdit {
	names := map[string]int{} // 移动之后每个文件名出现的次数
	name := func(p string) string { return Key(pathpkg.Base(p)) }
	for id, r := range v.recs {
		if r.Note.Trashed {
			continue
		}
		if p, ok := moves[id]; ok {
			names[name(p)]++
		} else {
			names[name(r.Note.Path)]++
		}
	}
	var out []linkEdit
	for id, r := range v.recs {
		if r.Note.Trashed || r.Note.Blob != "" || !strings.Contains(r.Note.Text, "[[") {
			continue
		}
		text := wikiLink.ReplaceAllStringFunc(r.Note.Text, func(m string) string {
			g := wikiLink.FindStringSubmatch(m)
			t := v.resolve(r.Note, g[2])
			if t == nil || t == r {
				return m
			}
			p, ok := moves[t.Note.ID]
			if !ok {
				return m
			}
			full := p
			if strings.EqualFold(pathpkg.Ext(p), ".md") {
				full = strings.TrimSuffix(p, pathpkg.Ext(p))
			}
			if strings.Contains(g[2], "/") || names[name(p)] > 1 {
				return g[1] + full + g[3]
			}
			return g[1] + pathpkg.Base(full) + g[3]
		})
		if text != r.Note.Text {
			out = append(out, linkEdit{id, text})
		}
	}
	return out
}

func (v *Vault) applyLink(l linkEdit) error {
	before := v.recs[l.id].Note.Text
	if err := v.absorbID(l.id); err != nil {
		return err
	}
	r := v.recs[l.id]
	if r.Note.Text != before {
		return nil // 刚被其他程序改过，不冒险改写
	}
	n := r.Note.Clone()
	n.Text = l.text
	_, err := v.commit(r, v.touch(n))
	return err
}
