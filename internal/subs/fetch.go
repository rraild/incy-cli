package subs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultUserAgent matches the desktop app so providers return the same
// subscription format and headers.
const DefaultUserAgent = "INCY/1.0 (Desktop)"

// FetchOptions controls one subscription fetch.
type FetchOptions struct {
	URL           string
	FallbackHosts []string
	UserAgent     string
	Client        *http.Client
	MaxBody       int64
}

// FetchResult is a fetched subscription response.
type FetchResult struct {
	Body             []byte
	Headers          http.Header
	UsedFallbackHost bool
}

// Fetch downloads a subscription URL. If the primary host fails (network
// error or non-2xx status), provider fallback hosts are tried in order.
// Errors never include the full URL, path or query string.
func Fetch(ctx context.Context, opts FetchOptions) (*FetchResult, error) {
	base, err := url.Parse(strings.TrimSpace(opts.URL))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("invalid subscription URL")
	}

	type candidate struct {
		u        *url.URL
		fallback bool
	}
	cands := []candidate{{u: base}}
	seen := map[string]bool{base.String(): true}
	for _, host := range opts.FallbackHosts {
		fu, ok := fallbackURL(base, host)
		if !ok || seen[fu.String()] {
			continue
		}
		seen[fu.String()] = true
		cands = append(cands, candidate{u: fu, fallback: true})
	}

	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	ua := opts.UserAgent
	if strings.TrimSpace(ua) == "" {
		ua = DefaultUserAgent
	}
	limit := opts.MaxBody
	if limit <= 0 {
		limit = MaxBody
	}

	var lastErr error
	for _, cand := range cands {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cand.u.String(), nil)
		if err != nil {
			lastErr = fmt.Errorf("%s: invalid request", safeEndpoint(cand.u))
			continue
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s: %s", safeEndpoint(cand.u), sanitizeError(err))
			continue
		}
		body, readErr := readLimited(resp.Body, limit)
		resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("%s: %s", safeEndpoint(cand.u), readErr)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("%s: HTTP %d", safeEndpoint(cand.u), resp.StatusCode)
			continue
		}
		return &FetchResult{
			Body:             body,
			Headers:          resp.Header.Clone(),
			UsedFallbackHost: cand.fallback,
		}, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("subscription request failed")
	}
	return nil, lastErr
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read failed")
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("subscription response is too large (limit %d MB)", limit>>20)
	}
	return b, nil
}

func fallbackURL(base *url.URL, host string) (*url.URL, bool) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, false
	}
	if strings.Contains(host, "://") {
		u, err := url.Parse(host)
		if err != nil || u.Host == "" {
			return nil, false
		}
		host = u.Host
	}
	host = strings.TrimSuffix(host, "/")
	if host == "" {
		return nil, false
	}
	if !strings.Contains(host, ":") && base.Port() != "" {
		host = net.JoinHostPort(host, base.Port())
	}
	cp := *base
	cp.Host = host
	return &cp, true
}

func safeEndpoint(u *url.URL) string {
	if u == nil {
		return "subscription"
	}
	if u.Host == "" {
		return u.Scheme
	}
	return u.Scheme + "://" + u.Host
}

// sanitizeError strips url.Error wrappers so the secret path/query never
// leaks into CLI messages.
func sanitizeError(err error) string {
	for i := 0; i < 8; i++ {
		var ue *url.Error
		if !errors.As(err, &ue) || ue.Err == nil {
			break
		}
		err = ue.Err
	}
	if err == nil {
		return "request failed"
	}
	return err.Error()
}

// SplitFallbackHosts turns the provider's fallbackHostsCsv into a clean list.
func SplitFallbackHosts(csv string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(csv, ",") {
		h := strings.TrimSpace(part)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}
