package bridge

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// PingThroughProxy measures latency by fetching testURL through the
// daemon's own HTTP proxy — an end-to-end sample while the tunnel is up.
// The core's PingConfig can't help then: it refuses to start a second
// instance while one is running (flat 10000ms, "single-instance core").
func PingThroughProxy(proxyAddr, testURL string, timeoutSec int) (int64, error) {
	u, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		return 0, err
	}
	tr := &http.Transport{
		Proxy:               http.ProxyURL(u),
		DisableCompression:  true,
		DisableKeepAlives:   true,
		MaxIdleConns:        1,
		MaxIdleConnsPerHost: 1,
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   time.Duration(timeoutSec) * time.Second,
	}

	start := time.Now()
	resp, err := client.Get(testURL)
	elapsed := time.Since(start)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("ping %s: HTTP %d", testURL, resp.StatusCode)
	}
	return elapsed.Milliseconds(), nil
}

// PublicIP fetches the public IP, optionally through an HTTP proxy.
// Uses httpbin.org because the routing profiles may send api.ipify.org's
// address to the direct outbound (it lands in the custom geoip:direct
// list), which would report the local IP even through the tunnel.
func PublicIP(proxyURL string, timeout time.Duration) (string, error) {
	tr := &http.Transport{}
	if proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	client := &http.Client{Transport: tr, Timeout: timeout}

	resp, err := client.Get("https://httpbin.org/ip")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Origin string `json:"origin"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 512)).Decode(&out) != nil {
		return "", fmt.Errorf("IP lookup failed (%s)", resp.Status)
	}
	ip := strings.TrimSpace(strings.Split(out.Origin, ",")[0])
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("invalid IP lookup response")
	}
	return ip, nil
}
