package issues

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// client never follows a redirect, so a token only ever reaches the configured
// server; a moved repository answers 3xx, which fails.
var client = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// token reads the file on every request, so a rotated token needs no restart.
// No error carries its content.
func token(file string) (string, error) {
	b, err := os.ReadFile(file) //nolint:gosec // the path is configuration
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	t := strings.TrimSpace(string(b))
	if t == "" || strings.ContainsFunc(t, func(r rune) bool { return r <= ' ' || r > unicode.MaxASCII }) {
		return "", errors.New("token file: empty or not a token")
	}
	return t, nil
}

// send makes one API request with the bearer token. A 2xx or a status in
// tolerate is success. No error repeats the answer of the server.
func send(ctx context.Context, tokenFile, method, url string, body any, tolerate ...int) error {
	t, err := token(tokenFile)
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+t)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "any-sdd")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 == 2 || slices.Contains(tolerate, resp.StatusCode) {
		return nil
	}
	if until, ok := rateLimit(resp); ok {
		return &RateLimited{Until: until}
	}
	return fmt.Errorf("%s %s: status %d", method, req.URL.Path, resp.StatusCode)
}

// rateLimit reads until when a 429, or a 403 that says so, refuses requests
// (GitHub and GitLab headers).
func rateLimit(resp *http.Response) (time.Time, bool) {
	h := resp.Header
	spent := h.Get("X-Ratelimit-Remaining") == "0" || h.Get("Ratelimit-Remaining") == "0"
	if resp.StatusCode != http.StatusTooManyRequests && (resp.StatusCode != http.StatusForbidden || h.Get("Retry-After") == "" && !spent) {
		return time.Time{}, false
	}
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil {
		return time.Now().Add(time.Duration(s) * time.Second), true
	}
	for _, name := range []string{"X-Ratelimit-Reset", "Ratelimit-Reset"} {
		if s, err := strconv.ParseInt(h.Get(name), 10, 64); err == nil {
			return time.Unix(s, 0), true
		}
	}
	return time.Now().Add(time.Minute), true
}
