package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func init() { retryBase = time.Millisecond }

var bg = context.Background()

// conform 是所有适配器必须满足的行为。
func conform(t *testing.T, r Remote) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if l, err := r.List(bg, "项目 甲/none"); err != nil || len(l) != 0 {
		t.Fatal("不存在的目录应返回空列表", l, err)
	}
	if _, err := r.Get(bg, "中文 笔记#1.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	must(r.Delete(bg, "项目 甲/a/9.md"))
	put := func(p string, data []byte) Entry {
		t.Helper()
		e, err := r.Put(bg, p, data)
		must(err)
		if e.Rev == "" || e.Dir || e.Size != int64(len(data)) || e.Name != path.Base(p) {
			t.Fatalf("Put 返回 %+v", e)
		}
		l, err := r.List(bg, strings.TrimPrefix(path.Dir(p), "."))
		must(err)
		if !slices.ContainsFunc(l, func(x Entry) bool { return x.Name == e.Name && x.Rev == e.Rev && x.Size == e.Size }) {
			t.Fatalf("List 与 Put 的版本不一致 %+v %+v", e, l)
		}
		return e
	}
	one := put("中文 笔记#1.md", []byte("one"))
	time.Sleep(10 * time.Millisecond)
	if two := put("中文 笔记#1.md", []byte("two")); one.Rev == two.Rev {
		t.Fatal("内容变化后版本应不同")
	}
	put("空.md", nil)
	if b, err := r.Get(bg, "空.md"); err != nil || len(b) != 0 {
		t.Fatal("空文件", b, err)
	}
	must(r.Delete(bg, "空.md"))
	if b, err := r.Get(bg, "中文 笔记#1.md"); err != nil || string(b) != "two" {
		t.Fatal("覆盖写入失败", string(b), err)
	}
	big := bytes.Repeat([]byte("0123456789"), 500_000)
	put("项目 甲/a/1.md", big)
	put("项目 甲/a/2.md", []byte("x"))
	if b, err := r.Get(bg, "项目 甲/a/1.md"); err != nil || !bytes.Equal(b, big) {
		t.Fatal("大文件不一致", len(b), err)
	}
	l, err := r.List(bg, "项目 甲")
	if err != nil || len(l) != 1 || l[0].Name != "a" || !l[0].Dir {
		t.Fatal(l, err)
	}
	must(r.Delete(bg, "项目 甲/a/1.md"))
	if l, err = r.List(bg, "项目 甲/a"); err != nil || len(l) != 1 || l[0].Name != "2.md" || l[0].Dir {
		t.Fatal(l, err)
	}
	if l, err = r.List(bg, ""); err != nil || len(l) != 2 {
		t.Fatal(l, err)
	}
}

func TestFolder(t *testing.T) {
	r, err := newFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conform(t, r)
	if _, err := newFolder("/no/such/dir"); err == nil {
		t.Fatal("应拒绝不存在的目录")
	}
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

type m = map[string]any

func has(files map[string][]byte, k string) bool { _, ok := files[k]; return ok }

func tokenAnswer() m { return m{"access_token": "good", "refresh_token": "r2", "expires_in": 3600} }

func checkRefreshed(t *testing.T, saved Token) {
	t.Helper()
	if saved.Access != "good" || saved.Refresh != "r2" {
		t.Fatalf("新令牌没有回写：%+v", saved)
	}
}

// 令牌未到期但已被服务端作废，用来测试刷新路径。
var stale = Token{Access: "stale", Refresh: "r1", Expiry: time.Now().Add(time.Hour)}

func TestOneDrive(t *testing.T) {
	files := map[string][]byte{}
	revs := map[string]int{}
	hiccup := true
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/login/token" {
			reply(w, 200, tokenAnswer())
			return
		}
		if k, ok := strings.CutPrefix(q.URL.Path, "/dl/"); ok {
			w.Write(files[k])
			return
		}
		if q.Header.Get("Authorization") != "Bearer good" {
			reply(w, 401, m{})
			return
		}
		if hiccup {
			hiccup = false
			w.WriteHeader(429)
			return
		}
		p := strings.TrimPrefix(q.URL.Path, "/g/me/drive/special/approot")
		action := path.Base(p)
		p = strings.TrimSuffix(p, "/"+action)
		if q.Method == "DELETE" {
			p, action = strings.TrimPrefix(q.URL.Path, "/g/me/drive/special/approot"), "delete"
		}
		p = strings.Trim(strings.Trim(p, ":"), "/")
		switch {
		case action == "content" && q.Method == "PUT":
			files[p], _ = io.ReadAll(q.Body)
			revs[p] = len(revs) + revs[p] + 1
			reply(w, 201, m{"name": path.Base(p), "cTag": fmt.Sprint("c", revs[p]), "size": len(files[p])})
		case action == "content":
			if !has(files, p) {
				reply(w, 404, m{})
				return
			}
			http.Redirect(w, q, (&url.URL{Path: "/dl/" + p}).String(), 302)
		case action == "delete":
			if !has(files, p) {
				reply(w, 404, m{})
				return
			}
			delete(files, p)
			w.WriteHeader(204)
		case action == "children":
			items := children(files, p)
			if len(items) == 0 {
				reply(w, 404, m{})
				return
			}
			out := []m{}
			skip, _ := strconv.Atoi(q.URL.Query().Get("skip"))
			it := items[skip] // 每页一条，测试分页
			full := path.Join(p, it.Name)
			e := m{"name": it.Name, "cTag": fmt.Sprint("c", revs[full]), "size": len(files[full]), "lastModifiedDateTime": "2026-01-01T00:00:00Z"}
			if it.Dir {
				e["folder"] = m{}
			}
			out = append(out, e)
			res := m{"value": out}
			if skip+1 < len(items) {
				res["@odata.nextLink"] = fmt.Sprintf("%s%s?skip=%d", srv.URL, q.URL.Path, skip+1)
			}
			reply(w, 200, res)
		}
	}))
	defer srv.Close()
	var saved Token
	d := newOneDrive(Config{ClientID: "c", Token: stale}, func(t Token) { saved = t })
	d.login, d.graph = srv.URL+"/login", srv.URL+"/g"
	conform(t, d)
	checkRefreshed(t, saved)
}

func children(files map[string][]byte, dir string) []Entry {
	var out []Entry
	for k := range files {
		if dir != "" {
			var ok bool
			if k, ok = strings.CutPrefix(k, dir+"/"); !ok {
				continue
			}
		}
		name, _, isDir := strings.Cut(k, "/")
		if e := (Entry{Name: name, Dir: isDir}); !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func TestErrorsDoNotLeakTokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close() // 模拟连接中断
	}))
	defer srv.Close()
	d := newOneDrive(Config{ClientID: "c", Token: Token{Access: "tok3n", Expiry: time.Now().Add(time.Hour)}}, nil)
	d.graph = srv.URL
	_, err := d.List(bg, "")
	if err == nil || strings.Contains(err.Error(), "tok3n") {
		t.Fatal(err)
	}
	d.tok.cur = Token{}
	if _, err := d.List(bg, ""); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
}
