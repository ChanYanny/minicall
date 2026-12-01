package transport

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"strconv"
	"time"
)

type HTTPConfig struct {
	DialTimeout         time.Duration
	KeepAlive           time.Duration
	MaxIdleConns        int
	MaxIdleConnsPerHost int
	IdleConnTimeout     time.Duration
	TLSHandshakeTimeout time.Duration
}

func DefaultHTTPConfig() HTTPConfig {
	return HTTPConfig{
		DialTimeout:         time.Second * 5,
		KeepAlive:           time.Second * 30,
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     time.Second * 90,
		TLSHandshakeTimeout: time.Second * 5,
	}
}

type HTTPOption func(*HTTPConfig)

func WithDialTimeout(d time.Duration) HTTPOption { return func(c *HTTPConfig) { c.DialTimeout = d } }

func WithMaxIdleConnsPerHost(n int) HTTPOption {
	return func(c *HTTPConfig) { c.MaxIdleConnsPerHost = n }
}

func newTransport(c HTTPConfig) *http.Transport {
	return &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   c.DialTimeout,
			KeepAlive: c.KeepAlive,
		}).DialContext,
		MaxIdleConns:          c.MaxIdleConns,
		MaxIdleConnsPerHost:   c.MaxIdleConnsPerHost,
		IdleConnTimeout:       c.IdleConnTimeout,
		TLSHandshakeTimeout:   c.TLSHandshakeTimeout,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

func NewHTTPClient(opts ...HTTPOption) *http.Client {
	cfg := DefaultHTTPConfig()
	for _, opt := range opts {
		opt(&cfg)
	}
	return &http.Client{
		Transport: newTransport(cfg),
	}
}

type RetryConfig struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
}

func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries: 3,
		BaseDelay:  500 * time.Millisecond,
		MaxDelay:   time.Second * 10,
	}
}

type Limiter interface {
	Wait(ctx context.Context) error
}

type Client struct {
	http    *http.Client
	retry   RetryConfig
	limiter Limiter
}

type Option func(*Client)

func WithRetry(cfg RetryConfig) Option { return func(c *Client) { c.retry = cfg } }

func WithLimiter(l Limiter) Option { return func(c *Client) { c.limiter = l } }

func WithHTTPOptions(opts ...HTTPOption) Option {
	return func(c *Client) {
		c.http = NewHTTPClient(opts...)
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) {
		if client != nil {
			c.http = client
		}
	}
}

func NewClient(opts ...Option) *Client {
	c := &Client{
		http:  NewHTTPClient(),
		retry: DefaultRetryConfig(),
	}
	for _, opt := range opts {
		opt(c)
	}
	c.retry = normalizeRetryConfig(c.retry)
	return c
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("req is nil")
	}
	ctx := req.Context()
	if c.limiter != nil {
		if err := c.limiter.Wait(ctx); err != nil {
			return nil, err
		}
	}
	var lastErr error
	for attempt := 0; attempt <= c.retry.MaxRetries; attempt++ {
		if req.Body != nil && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req.Body = body
		}
		resp, err := c.http.Do(req)
		var wait time.Duration
		switch {
		case err != nil:
			lastErr, wait = err, backoff(attempt, c.retry)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			wait = retryAfter(resp) // 优先使用服务端的 Retry-After
			if wait <= 0 {
				wait = backoff(attempt, c.retry)
			}
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("服务端返回 %d", resp.StatusCode)
		default:
			return resp, nil
		}
		if attempt == c.retry.MaxRetries {
			break
		}
		if !sleep(ctx, wait) {
			return nil, ctx.Err()
		}
	}
	return nil, fmt.Errorf("重试 %d 次后仍失败：%w", c.retry.MaxRetries, lastErr)
}

func backoff(attempt int, cfg RetryConfig) time.Duration {
	if cfg.BaseDelay <= 0 {
		return 0
	}

	// 指数退避：第 n 次重试等待 BaseDelay * 2^n，并封顶到 MaxDelay
	d := min(cfg.BaseDelay<<time.Duration(attempt), cfg.MaxDelay)

	// 抖动：在 [0, 0.2d) 内随机取值，打散重试时刻，避免大量客户端同时重试（惊群）
	jitter := time.Duration(rand.Int63n(int64(d) / 5))

	// 最终落在 [0.9d, 1.1d)，即在 d 的基础上上下浮动约 10%
	return d - (d / 10) + jitter
}

func retryAfter(resp *http.Response) time.Duration {
	if resp == nil {
		return 0
	}
	v := resp.Header.Get("Retry-After")
	if v == "" {
		return 0
	}
	if sec, err := strconv.Atoi(v); err == nil {
		if sec <= 0 {
			return 0
		}
		return time.Duration(sec) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// sleep 等待 d 时长，若期间 ctx 被取消则提前返回 false
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func normalizeRetryConfig(cfg RetryConfig) RetryConfig {
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	}
	if cfg.BaseDelay < 0 {
		cfg.BaseDelay = 0
	}
	if cfg.MaxDelay <= 0 {
		cfg.MaxDelay = cfg.BaseDelay
	}
	if cfg.MaxDelay < cfg.BaseDelay {
		cfg.MaxDelay = cfg.BaseDelay
	}
	return cfg
}
