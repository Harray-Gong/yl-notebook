// Package note 定义仓库里的一个文件，以及 frontmatter 的读写。
package note

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
	"time"
)

// Note 是仓库里的一个文件：Markdown 笔记（Text）或附件（Blob）。
// Text 就是文件的完整原文，包括 frontmatter，不做任何改写。
type Note struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"` // 相对仓库根目录，用 "/" 分隔
	Text      string    `json:"text,omitempty"`
	Blob      string    `json:"blob,omitempty"` // 附件内容的 SHA-256
	Size      int64     `json:"size,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Trashed   bool      `json:"trashed,omitempty"`
	Rev       int       `json:"rev"` // 本机修改次数，编辑器用它发现期间的其他修改
}

func (n *Note) Clone() *Note {
	c := *n
	return &c
}

// NewID 返回 128 位随机 ID。
func NewID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func Sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Hash 是文件内容的 SHA-256。
func (n *Note) Hash() string {
	if n.Blob != "" {
		return n.Blob
	}
	return Sum([]byte(n.Text))
}

func (n *Note) Title() string  { return strings.TrimSuffix(path.Base(n.Path), path.Ext(n.Path)) }
func (n *Note) Folder() string { return strings.TrimPrefix(path.Dir(n.Path), ".") }

// Suffix 在扩展名前插入一段文字。
func Suffix(p, s string) string {
	ext := path.Ext(p)
	return strings.TrimSuffix(p, ext) + s + ext
}

const conflictMark = " (冲突副本 "

// ConflictPath 返回冲突副本的文件名。它只取决于内容，重复处理同一个冲突不会越积越多。
func ConflictPath(p, hash string) string { return Suffix(p, conflictMark+hash[:6]+")") }

// Conflict 判断这个文件是不是冲突副本，改名后即不再是。
func (n *Note) Conflict() bool { return strings.Contains(path.Base(n.Path), conflictMark) }
