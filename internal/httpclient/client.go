package httpclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// Request holds data needed to perform an HTTP call.
type Request struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

// Response is the normalized HTTP response payload.
type Response struct {
	StatusCode int
	Status     string
	Headers    http.Header
	Body       []byte
}

// Do executes an HTTP request and returns the response with elapsed time.
func Do(ctx context.Context, req Request) (*Response, time.Duration, error) {
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, bytes.NewReader(req.Body))
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	client := &http.Client{}
	start := time.Now()
	httpResp, err := client.Do(httpReq)
	elapsed := time.Since(start)
	if err != nil {
		return nil, elapsed, fmt.Errorf("execute request: %w", err)
	}
	defer httpResp.Body.Close()

	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, elapsed, fmt.Errorf("read response body: %w", err)
	}

	return &Response{
		StatusCode: httpResp.StatusCode,
		Status:     httpResp.Status,
		Headers:    httpResp.Header.Clone(),
		Body:       body,
	}, elapsed, nil
}

// BuildURL builds a request URL from base URL, path and query params.
func BuildURL(baseURL, reqPath string, query map[string]string) (string, error) {
	if strings.HasPrefix(reqPath, "http://") || strings.HasPrefix(reqPath, "https://") {
		u, err := url.Parse(reqPath)
		if err != nil {
			return "", fmt.Errorf("parse request URL: %w", err)
		}
		applyQuery(u, query)
		return u.String(), nil
	}

	if baseURL == "" {
		return "", fmt.Errorf("base URL is required when path is not absolute")
	}

	base, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("parse base URL: %w", err)
	}

	if !base.IsAbs() {
		return "", fmt.Errorf("base URL must be absolute")
	}

	sanitizedPath := "/" + strings.TrimLeft(reqPath, "/")
	base.Path = path.Join(base.Path, sanitizedPath)
	applyQuery(base, query)

	return base.String(), nil
}

func applyQuery(u *url.URL, query map[string]string) {
	if len(query) == 0 {
		return
	}

	values := u.Query()
	for k, v := range query {
		values.Set(k, v)
	}
	u.RawQuery = values.Encode()
}
