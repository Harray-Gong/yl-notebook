// Package remote 提供云盘适配器。所有路径都是相对云端笔记文件夹、用 "/" 分隔的路径。
package remote

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrNotFound = errors.New("云端文件不存在")
	ErrAuth     = errors.New("云盘授权已失效，请重新连接")
)

type Entry struct {
	Name    string
	Dir     bool
	Rev     string // 内容每次变化都会不同；只用来比较是否相同
	Size    int64
	ModTime time.Time
}

// Remote 是同步引擎需要的全部能力。List 对不存在的目录返回空列表。
type Remote interface {
	List(ctx context.Context, dir string) ([]Entry, error)
	Get(ctx context.Context, path string) ([]byte, error)
	// Put 写入或覆盖文件，返回写入后的条目。
	Put(ctx context.Context, path string, data []byte) (Entry, error)
	Delete(ctx context.Context, path string) error
}

const (
	ProviderFolder   = "folder"
	ProviderOneDrive = "onedrive"
)

// ClientBaidu 表示文件夹由百度网盘客户端的“同步空间”上传。
const ClientBaidu = "baidu"

// ClientAliyun 表示文件夹由阿里云盘客户端的“自动同步文件夹”上传，它可以选任意文件夹。
const ClientAliyun = "aliyun"

type Token struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	Expiry  time.Time `json:"expiry"`
}

// Config 由系统加密后保存在本机，不会上传。
type Config struct {
	Provider string `json:"provider"`
	Path     string `json:"path"`      // folder：目录；其他：云盘内的应用目录名
	ClientID string `json:"client_id"` // OneDrive Client ID
	Token    Token  `json:"token"`
	Client   string `json:"client,omitempty"` // folder：由哪个网盘的客户端负责上传
}

// ID 是这个连接在本机的名字。每个网盘最多一个连接，不论通过客户端还是账号授权。
func (c Config) ID() string {
	if c.Client != "" {
		return c.Client
	}
	return c.Provider
}

// Auth 是一次进行中的授权。界面展示 UserCode/VerifyURL，同时调用 Wait 等待结果。
type Auth struct {
	UserCode  string
	VerifyURL string
	Wait      func(ctx context.Context) (Token, error)
}

// StartAuth 发起授权。返回 nil 表示该提供方不需要授权。
func StartAuth(ctx context.Context, cfg Config) (*Auth, error) {
	if cfg.Provider != ProviderFolder && cfg.ClientID == "" {
		return nil, errors.New("请先填写应用 ID")
	}
	switch cfg.Provider {
	case ProviderFolder:
		return nil, nil
	case ProviderOneDrive:
		return newOneDrive(cfg, nil).startAuth(ctx)
	}
	return nil, fmt.Errorf("未知的云盘类型 %q", cfg.Provider)
}

// Open 创建适配器。令牌刷新后通过 onToken 立即回写。
func Open(cfg Config, onToken func(Token)) (Remote, error) {
	switch cfg.Provider {
	case ProviderFolder:
		return newFolder(cfg.Path)
	case ProviderOneDrive:
		return newOneDrive(cfg, onToken), nil
	}
	return nil, fmt.Errorf("未知的云盘类型 %q", cfg.Provider)
}

func poll(ctx context.Context, interval, lifetime time.Duration, try func() (done bool, err error)) error {
	ctx, cancel := context.WithTimeoutCause(ctx, lifetime, errors.New("授权超时，请重试"))
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(interval):
		}
		if done, err := try(); done || err != nil {
			return err
		}
	}
}
