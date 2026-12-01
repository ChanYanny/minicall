package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ChanYanny/minicall/internal/llm"
	"github.com/ChanYanny/minicall/internal/transport"
)

var (
	requestTimeout = 2 * time.Minute
)

type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type Config struct {
	BaseURL string
	APIKey  string
	Model   string
}

func loadConfigFromEnv() (Config, error) {
	cfg := Config{
		BaseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("LLM_BASE_URL")), "/"),
		APIKey:  strings.TrimSpace(os.Getenv("LLM_API_KEY")),
		Model:   strings.TrimSpace(os.Getenv("LLM_MODEL")),
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	var missing []string
	if c.BaseURL == "" {
		missing = append(missing, "LLM_BASE_URL")
	}
	if c.APIKey == "" {
		missing = append(missing, "LLM_API_KEY")
	}
	if c.Model == "" {
		missing = append(missing, "LLM_MODEL")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s are required", strings.Join(missing, ", "))
	}
	parsed, err := url.Parse(c.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("LLM_BASE_URL is invalid: %q", c.BaseURL)
	}
	return nil
}

func runOnce(parent context.Context, cfg Config, question string) error {
	ctx, cancel := context.WithTimeout(parent, requestTimeout)
	defer cancel()

	resp, err := callModel(ctx, transport.NewClient(), cfg, question)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, resp.Content)
	return nil
}

func callModel(ctx context.Context, client httpDoer, cfg Config, question string) (*llm.ChatResponse, error) {
	if client == nil {
		return nil, errors.New("client is nil")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, errors.New("question is empty")
	}
	payload := llm.ChatRequest{
		Model: cfg.Model,
		Messages: []llm.Message{
			{
				Role:    llm.RoleUser,
				Content: question,
			},
		},
		Stream: false,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		cfg.BaseURL+"/chat/completions",
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("context canceled: %w", ctx.Err())
		}
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if readErr != nil {
			return nil, fmt.Errorf("response status code: %d, error: %w", resp.StatusCode, readErr)
		}
		message := strings.TrimSpace(string(raw))
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		if len(message) > 512 {
			message = message[:512] + "..."
		}
		return nil, fmt.Errorf("response status code: %d, message: %s", resp.StatusCode, message)
	}
	result, err := llm.DecodeChatResponse(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return result, nil
}
