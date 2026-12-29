// Package subs fetches and parses INCY (V2Ray-style) subscriptions without
// the desktop app. It understands plain/base64/gzip link lists and the most
// common share-link schemes, and can synthesise a standalone Xray config for
// every parsed server.
package subs

import (
	"fmt"
	"net/http"
	"strings"
)

// Server is one parsed subscription entry.
type Server struct {
	Name     string
	Address  string
	Port     int
	Protocol string // VLESS, TROJAN, SHADOWSOCKS, HYSTERIA2, VMESS, SOCKS5

	UUID       string
	Password   string
	Method     string
	Flow       string
	Encryption string
	AlterID    int

	Network       string
	Security      string
	SNI           string
	Fingerprint   string
	PublicKey     string
	ShortID       string
	SpiderX       string
	Path          string
	Host          string
	ServiceName   string
	Authority     string
	ALPN          string
	HeaderType    string
	XHTTPMode     string
	XHTTPExtra    string
	Finalmask     string
	Hy2Obfs       string
	Hy2ObfsPass   string
	Hy2UpMbps     int
	Hy2DownMbps   int
	AllowInsecure bool
}

// Parsed is the result of decoding one subscription response.
type Parsed struct {
	Servers []Server
	Meta    Meta
	// Skipped counts lines that were not supported share links, broken up by
	// reason/scheme. Reasons never contain the link itself.
	Skipped   int
	SkippedBy map[string]int
}

// ParseResponse decodes a fetched subscription body and parses both metadata
// and share links.
func ParseResponse(body []byte, headers http.Header) (Parsed, error) {
	var out Parsed
	parseHeaders(headers, &out.Meta)

	text, err := DecodeBody(body)
	if err != nil {
		return out, err
	}
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return out, fmt.Errorf("unsupported subscription format: JSON; refresh it in INCY Desktop")
	}

	out.SkippedBy = map[string]int{}
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			parseMetaLine(line, &out.Meta)
			continue
		}
		srv, err := ParseLink(line)
		if err != nil {
			out.Skipped++
			out.SkippedBy[skipReason(err)]++
			continue
		}
		out.Servers = append(out.Servers, srv)
	}
	if len(out.Servers) == 0 {
		return out, fmt.Errorf("no supported servers in subscription")
	}
	return out, nil
}

func skipReason(err error) string {
	msg := err.Error()
	switch {
	case msg == `unsupported scheme "wireguard"`:
		return "wireguard"
	case msg == `unsupported scheme "http"`:
		return "http"
	case strings.HasPrefix(msg, "unsupported scheme "):
		return "unsupported"
	case strings.Contains(msg, "plugin"):
		return "shadowsocks-plugin"
	default:
		return "invalid-link"
	}
}
