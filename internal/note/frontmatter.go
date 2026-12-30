package note

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Meta 是应用用到的 Obsidian 属性（frontmatter）。其他属性原样保留。
type Meta struct {
	Tags   []string
	Pinned bool
}

const bom = "\ufeff"

// Split 把原文分成 frontmatter（含分隔线）和正文。没有或无法解析时 front 为空，正文是全部原文。
func Split(text string) (front, body string) {
	s := strings.TrimPrefix(text, bom)
	if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
		return "", text
	}
	start := strings.IndexByte(s, '\n') + 1
	for i := start; i < len(s); {
		end := len(s)
		if j := strings.IndexByte(s[i:], '\n'); j >= 0 {
			end = i + j + 1
		}
		if strings.TrimRight(s[i:end], " \t\r\n") == "---" {
			if _, ok := parse(s[start:i]); !ok {
				return "", text
			}
			return s[:end], s[end:]
		}
		i = end
	}
	return "", text
}

func parse(src string) (*yaml.Node, bool) {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(src), &doc) != nil {
		return nil, false
	}
	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.MappingNode}, true
	}
	return doc.Content[0], doc.Content[0].Kind == yaml.MappingNode
}

func inner(front string) string {
	lines := strings.SplitAfter(front, "\n")
	if len(lines) < 3 {
		return ""
	}
	end := len(lines) - 1
	for end > 0 && strings.TrimSpace(lines[end]) != "---" {
		end--
	}
	return strings.Join(lines[1:end], "")
}

func find(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func ReadMeta(front string) Meta {
	out := Meta{Tags: []string{}}
	if front == "" {
		return out
	}
	m, _ := parse(inner(front))
	if i := find(m, "pinned"); i >= 0 {
		out.Pinned = m.Content[i+1].Value == "true"
	}
	for _, key := range []string{"tags", "tag"} {
		i := find(m, key)
		if i < 0 {
			continue
		}
		switch v := m.Content[i+1]; v.Kind {
		case yaml.SequenceNode:
			for _, t := range v.Content {
				out.Tags = append(out.Tags, t.Value)
			}
		case yaml.ScalarNode:
			if v.Tag != "!!null" {
				out.Tags = append(out.Tags, strings.FieldsFunc(v.Value, func(r rune) bool { return r == ',' || r == ' ' })...)
			}
		}
	}
	out.Tags = CleanTags(out.Tags)
	return out
}

func CleanTags(in []string) []string {
	out := []string{}
	for _, t := range in {
		// Obsidian 的标签不能包含空格
		t = strings.Join(strings.Fields(strings.TrimPrefix(strings.TrimSpace(t), "#")), "-")
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// WriteMeta 只改动发生变化的属性，返回新的 frontmatter；没有任何属性时返回空。
func WriteMeta(front string, m Meta) string {
	m.Tags = CleanTags(m.Tags)
	old := ReadMeta(front)
	if old.Pinned == m.Pinned && slices.Equal(old.Tags, m.Tags) {
		return front
	}
	root := &yaml.Node{Kind: yaml.MappingNode}
	if front != "" {
		root, _ = parse(inner(front))
	}
	root.Style = 0
	set := func(key string, v *yaml.Node) {
		i := find(root, key)
		switch {
		case i >= 0 && v == nil:
			root.Content = slices.Delete(root.Content, i, i+2)
		case i >= 0:
			root.Content[i+1] = v
		case v != nil:
			root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
		}
	}
	if old.Pinned != m.Pinned {
		var v *yaml.Node
		if m.Pinned {
			v = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}
		}
		set("pinned", v)
	}
	if !slices.Equal(old.Tags, m.Tags) {
		var v *yaml.Node
		if len(m.Tags) > 0 {
			v = &yaml.Node{Kind: yaml.SequenceNode}
			for _, t := range m.Tags {
				v.Content = append(v.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: t})
			}
		}
		set("tag", nil)
		set("tags", v)
	}
	if len(root.Content) == 0 {
		return ""
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if enc.Encode(root) != nil {
		return front
	}
	nl := "\n"
	if strings.Contains(front, "\r\n") {
		nl = "\r\n"
	}
	return strings.ReplaceAll("---\n"+b.String()+"---\n", "\n", nl)
}

var (
	codeBlock = regexp.MustCompile("(?s)```.*?(```|$)|`[^`\n]*`")
	inlineTag = regexp.MustCompile(`(?:^|\s)#([\p{L}\p{N}_/\-]*[\p{L}_/\-][\p{L}\p{N}_/\-]*)`)
)

// InlineTags 返回正文里的 #标签，不含代码中的。
func InlineTags(body string) []string {
	if !strings.Contains(body, "#") {
		return nil
	}
	var out []string
	for _, m := range inlineTag.FindAllStringSubmatch(codeBlock.ReplaceAllString(body, ""), -1) {
		out = append(out, m[1])
	}
	return out
}
