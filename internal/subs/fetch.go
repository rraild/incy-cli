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
	// The default Referer can contain the subscription key, even on a
	// cross-host redirect. Keep the caller's redirect policy and timeout.
	local := *client
	local.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		if len(via) >= 10 || (via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https") {
			return http.ErrUseLastResponse
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(req, via)
		}
		return nil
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
			lastErr = fmt.Errorf("invalid subscription request")
			continue
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")

		resp, err := local.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("subscription: %s", sanitizeError(err))
			continue
		}
		body, readErr := readLimited(resp.Body, limit)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		// A 206 response may end at a valid link and silently drop the rest.
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Range") != "" {
			lastErr = fmt.Errorf("subscription: HTTP %d", resp.StatusCode)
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

// Even the nested error can contain the entire Location header or URL.
func sanitizeError(err error) string {
	var networkErr net.Error
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.Canceled):
		return "request cancelled"
	case errors.As(err, &networkErr) && networkErr.Timeout():
		return "request timed out"
	case errors.As(err, &dnsErr):
		return "DNS lookup failed"
	default:
		return "request failed; check network, TLS and redirects"
	}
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
