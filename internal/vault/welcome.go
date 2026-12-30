package vault

import (
	_ "embed"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"ylnotebook/internal/note"
)

//go:embed welcome.md
var welcomeText string

const welcomeTitle = "欢迎使用 YL 笔记"

// Greet 在第一次打开一个空的笔记文件夹时放入欢迎文档，只做一次，删掉后不会再出现。
// 已有笔记，或 clouds 里的云盘目录已有笔记（换了新电脑）时都不放。
func (v *Vault) Greet(clouds []string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.state.Greeted {
		return nil
	}
	v.state.Greeted = true
	if err := v.saveState(); err != nil {
		return err
	}
	dir := v.templateFolder()
	for _, r := range v.recs {
		if !r.Note.Trashed && !InFolder(r.Note.Path, dir) {
			return nil
		}
	}
	for _, c := range clouds {
		empty := true
		err := filepath.WalkDir(c, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(c, p)
			if err != nil || rel == "." {
				return err
			}
			if Ignored(d.Name()) || InFolder(filepath.ToSlash(rel), dir) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				empty = false
				return fs.SkipAll
			}
			return nil
		})
		if err != nil || !empty { // 读不了时也不放，免得和云盘里的混在一起
			return nil
		}
	}
	_, err := v.create(Edit{Title: welcomeTitle, Body: lf(welcomeText)})
	return err
}

// Welcome 返回欢迎文档，没有时新建一篇。
func (v *Vault) Welcome() (*note.Note, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, r := range v.recs {
		if !r.Note.Trashed && strings.EqualFold(r.Note.Title(), welcomeTitle) {
			return r.Note.Clone(), nil
		}
	}
	return v.create(Edit{Title: welcomeTitle, Body: lf(welcomeText)})
}

// welcomeHashes 是各版本欢迎文档原文的 note.Sum。改了 welcome.md 就在这里加一行，旧的保留。
var welcomeHashes = []string{
	"a77f5450ee69a2a9475fe54c59a431b754619785320c5972006b59001f01ec1c", // 0.1.0
	"55052313aa8c383cda13cdd12d93a9a31ac560296c826cf823d4ef316fb0117d", // 0.1.1
}

// IsWelcome 判断内容是不是没动过的欢迎文档。
func IsWelcome(hash string) bool { return slices.Contains(welcomeHashes, hash) }
