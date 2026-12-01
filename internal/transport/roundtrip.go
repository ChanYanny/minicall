package transport

import (
	"fmt"
	"net/http"
	"time"
)

type retryTransport struct {
	base    http.RoundTripper
	retry   RetryConfig
	limiter Limiter
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	if req.Body != nil {
		defer req.Body.Close()
	}
	if t.limiter != nil {
		if err := t.limiter.Wait(ctx); err != nil {
			return nil, err
		}
	}
	var lastErr error
	for attempt := 0; attempt <= t.retry.MaxRetries; attempt++ {
		r := req
		if req.Body != nil && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			r = req.Clone(ctx)
			r.Body = body
		}
		resp, err := t.base.RoundTrip(r) // 真正发送请求
		var wait time.Duration
		switch {
		case err != nil:
			lastErr, wait = err, backoff(attempt, t.retry)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			wait = retryAfter(resp)
			if wait <= 0 {
				wait = backoff(attempt, t.retry)
			}
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("服务端返回 %d", resp.StatusCode)
		default:
			return resp, nil
		}
		if attempt == t.retry.MaxRetries {
			break
		}
		if !sleep(ctx, wait) {
			return nil, ctx.Err()
		}
	}
	return nil, fmt.Errorf("重试 %d 次后仍失败：%w", t.retry.MaxRetries, lastErr)
}

func NewRetryHTTPClient(retry RetryConfig, limiter Limiter, opts ...HTTPOption) *http.Client {
	cfg := DefaultHTTPConfig()
	for _, opt := range opts {
		opt(&cfg)
	}
	return &http.Client{
		Transport: &retryTransport{
			base:    newTransport(cfg),
			retry:   retry,
			limiter: limiter,
		},
	}
}
