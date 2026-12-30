package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// oneDrive 使用 Microsoft Graph 的应用专属文件夹（approot），应用看不到网盘里的其他文件。
type oneDrive struct {
	login, graph string
	clientID     string
	tok          *tokens
}

const oneDriveScope = "Files.ReadWrite.AppFolder offline_access"

func newOneDrive(cfg Config, save func(Token)) *oneDrive {
	d := &oneDrive{
		login:    "https://login.microsoftonline.com/common/oauth2/v2.0",
		graph:    "https://graph.microsoft.com/v1.0",
		clientID: cfg.ClientID,
	}
	d.tok = &tokens{cur: cfg.Token, save: save, refresh: func(ctx context.Context, rt string) (tokenReply, error) {
		return d.token(ctx, form("grant_type", "refresh_token", "client_id", d.clientID, "refresh_token", rt, "scope", oneDriveScope))
	}}
	return d
}

func (d *oneDrive) token(ctx context.Context, v url.Values) (t tokenReply, err error) {
	r, err := do(ctx, http.MethodPost, d.login+"/token", formHeader(), []byte(v.Encode()))
	if err != nil {
		return t, err
	}
	return t, decode(r, &t)
}

func (d *oneDrive) startAuth(ctx context.Context) (*Auth, error) {
	r, err := do(ctx, http.MethodPost, d.login+"/devicecode", formHeader(),
		[]byte(form("client_id", d.clientID, "scope", oneDriveScope).Encode()))
	if err != nil {
		return nil, err
	}
	var dc struct {
		tokenReply
		DeviceCode string  `json:"device_code"`
		UserCode   string  `json:"user_code"`
		URI        string  `json:"verification_uri"`
		Interval   float64 `json:"interval"`
	}
	if err := decode(r, &dc); err != nil {
		return nil, err
	}
	if dc.DeviceCode == "" {
		return nil, dc.err()
	}
	interval := time.Duration(max(dc.Interval, 5)) * time.Second
	return &Auth{UserCode: dc.UserCode, VerifyURL: dc.URI, Wait: func(ctx context.Context) (tok Token, err error) {
		err = poll(ctx, interval, time.Duration(dc.ExpiresIn)*time.Second, func() (bool, error) {
			t, err := d.token(ctx, form("grant_type", "urn:ietf:params:oauth:grant-type:device_code", "client_id", d.clientID, "device_code", dc.DeviceCode))
			switch {
			case err != nil:
				return false, err
			case t.AccessToken != "":
				tok = t.token("")
				return true, nil
			case t.Error == "authorization_pending" || t.Error == "slow_down":
				return false, nil
			}
			return false, t.err()
		})
		return tok, err
	}}, nil
}

func (d *oneDrive) call(ctx context.Context, method, rawURL string, body []byte) (*response, error) {
	access, err := d.tok.get(ctx)
	if err != nil {
		return nil, err
	}
	for try := 0; ; try++ {
		h := http.Header{"Authorization": {"Bearer " + access}}
		if body != nil {
			h.Set("Content-Type", "application/octet-stream")
		}
		r, err := do(ctx, method, rawURL, h, body)
		if err != nil {
			return nil, err
		}
		if r.status == http.StatusUnauthorized && try == 0 {
			if access, err = d.tok.expired(ctx, access); err != nil {
				return nil, err
			}
			continue
		}
		if r.status == http.StatusNotFound {
			return nil, ErrNotFound
		}
		if !r.ok() {
			var e struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			json.Unmarshal(r.body, &e)
			return nil, fmt.Errorf("OneDrive 出错（HTTP %d）：%s %s", r.status, e.Error.Code, e.Error.Message)
		}
		return r, nil
	}
}

func (d *oneDrive) item(p string) string {
	if p == "" {
		return d.graph + "/me/drive/special/approot"
	}
	return d.graph + "/me/drive/special/approot:/" + (&url.URL{Path: p}).EscapedPath() + ":"
}

type driveItem struct {
	Name     string    `json:"name"`
	Folder   *struct{} `json:"folder"`
	CTag     string    `json:"cTag"` // 只在内容变化时改变
	Size     int64     `json:"size"`
	Modified time.Time `json:"lastModifiedDateTime"`
}

func (i driveItem) entry() Entry {
	return Entry{i.Name, i.Folder != nil, i.CTag, i.Size, i.Modified}
}

func (d *oneDrive) List(ctx context.Context, dir string) ([]Entry, error) {
	next := d.item(dir) + "/children?$top=200&$select=name,folder,cTag,size,lastModifiedDateTime"
	var out []Entry
	for next != "" {
		if !strings.HasPrefix(next, d.graph+"/") {
			return nil, errors.New("OneDrive 返回了异常的分页地址")
		}
		r, err := d.call(ctx, http.MethodGet, next, nil)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var page struct {
			Value []driveItem
			Next  string `json:"@odata.nextLink"`
		}
		if err := decode(r, &page); err != nil {
			return nil, err
		}
		for _, f := range page.Value {
			out = append(out, f.entry())
		}
		next = page.Next
	}
	return out, nil
}

func (d *oneDrive) Get(ctx context.Context, p string) ([]byte, error) {
	// 302 会跳到预签名地址；Go 的客户端跨域跳转时会自动去掉 Authorization。
	r, err := d.call(ctx, http.MethodGet, d.item(p)+"/content", nil)
	if err != nil {
		return nil, err
	}
	return r.body, nil
}

func (d *oneDrive) Put(ctx context.Context, p string, data []byte) (Entry, error) {
	if data == nil {
		data = []byte{}
	}
	r, err := d.call(ctx, http.MethodPut, d.item(p)+"/content?@microsoft.graph.conflictBehavior=replace", data)
	if err != nil {
		return Entry{}, err
	}
	var i driveItem
	if err := decode(r, &i); err != nil {
		return Entry{}, err
	}
	return i.entry(), nil
}

func (d *oneDrive) Delete(ctx context.Context, p string) error {
	_, err := d.call(ctx, http.MethodDelete, d.item(p), nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
