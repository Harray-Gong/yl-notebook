package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxDownload = 64 << 20

// 连接阶段单独限时，断网时能较快给出提示；整体时限留给大附件传输。
var httpClient = &http.Client{Timeout: 10 * time.Minute, Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
	ForceAttemptHTTP2:     true,
	IdleConnTimeout:       90 * time.Second,
}}

// retryBase 是重试的基础间隔，测试中会调小。
var retryBase = time.Second

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r *response) ok() bool { return r.status >= 200 && r.status < 300 }

// do 发送请求，遇到限流、服务端错误和网络错误时退避重试。
func do(ctx context.Context, method, rawURL string, header http.Header, body []byte) (*response, error) {
	var last error
	for attempt := range 4 {
		if attempt > 0 {
			wait := retryBase << (attempt - 1)
			var ra retryAfter
			if errors.As(last, &ra) && ra.after > wait {
				wait = min(ra.after, time.Minute)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
		if err != nil {
			return nil, errors.New("请求地址无效")
		}
		for k, vs := range header {
			req.Header[k] = vs
		}
		res, err := httpClient.Do(req)
		if err != nil {
			last = scrub(err)
			continue
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
		res.Body.Close()
		if err != nil {
			last = scrub(err)
			continue
		}
		if len(data) > maxDownload {
			return nil, errors.New("云端文件过大")
		}
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
			sec, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			last = retryAfter{fmt.Errorf("云盘服务繁忙（HTTP %d）", res.StatusCode), time.Duration(sec) * time.Second}
			continue
		}
		return &response{res.StatusCode, res.Header, data}, nil
	}
	return nil, last
}

type retryAfter struct {
	error
	after time.Duration
}

// scrub 去掉 url.Error 里的完整地址，避免把访问令牌带进错误信息。
func scrub(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		host := ""
		if u, e := url.Parse(ue.URL); e == nil {
			host = u.Host
		}
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		return fmt.Errorf("连接 %s 失败：%w", host, ue.Err)
	}
	return err
}

func form(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func formHeader() http.Header {
	return http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
}

func decode(r *response, out any) error {
	if err := json.Unmarshal(r.body, out); err != nil {
		return fmt.Errorf("云盘返回了无法识别的内容（HTTP %d）", r.status)
	}
	return nil
}

type tokenReply struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	ExpiresIn    float64 `json:"expires_in"`
	Error        string  `json:"error"`
	Description  string  `json:"error_description"`
	Code         string  `json:"code"`
	Message      string  `json:"message"`
}

func (t tokenReply) token(oldRefresh string) Token {
	if t.RefreshToken == "" {
		t.RefreshToken = oldRefresh
	}
	return Token{t.AccessToken, t.RefreshToken, time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)}
}

func (t tokenReply) err() error {
	msg := t.Description
	if msg == "" {
		msg = t.Message
	}
	msg, _, _ = strings.Cut(msg, "\r\n")
	if len([]rune(msg)) > 200 {
		msg = string([]rune(msg)[:200]) + "…"
	}
	return fmt.Errorf("授权失败：%s%s %s", t.Error, t.Code, msg)
}

// tokens 负责令牌缓存和刷新，保证同一时刻只刷新一次。
type tokens struct {
	mu      sync.Mutex
	cur     Token
	refresh func(ctx context.Context, refreshToken string) (tokenReply, error)
	save    func(Token)
}

func (t *tokens) get(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur.Access != "" && time.Until(t.cur.Expiry) > 2*time.Minute {
		return t.cur.Access, nil
	}
	return t.renew(ctx)
}

// expired 在服务端拒绝 used 令牌后调用。
func (t *tokens) expired(ctx context.Context, used string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur.Access != used && t.cur.Access != "" {
		return t.cur.Access, nil
	}
	return t.renew(ctx)
}

func (t *tokens) renew(ctx context.Context) (string, error) {
	if t.cur.Refresh == "" {
		return "", ErrAuth
	}
	r, err := t.refresh(ctx, t.cur.Refresh)
	if err != nil {
		return "", err // 网络问题，不等于授权失效
	}
	if r.AccessToken == "" {
		return "", fmt.Errorf("%w（%s%s）", ErrAuth, r.Error, r.Code)
	}
	t.cur = r.token(t.cur.Refresh)
	if t.save != nil {
		t.save(t.cur)
	}
	return t.cur.Access, nil
}
