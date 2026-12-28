// Package subs fetches and parses INCY (V2Ray-style) subscriptions without
// the desktop app. It understands plain/base64/gzip link lists and the most
// common share-link schemes, and can synthesise a standalone Xray config for
// every parsed server.
package subs

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// MaxBody is the largest subscription response the CLI will decode.
const MaxBody = 8 << 20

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

// UserInfo is the provider-reported traffic quota.
type UserInfo struct {
	Upload   int64
	Download int64
	Total    int64
	Expire   int64
}

// Meta is subscription metadata found in response headers or #-lines.
type Meta struct {
	UserInfo    UserInfo
	HasUserInfo bool

	ProfileTitle   string
	SupportURL     string
	WebPageURL     string
	AnnounceURL    string
	Announce       string
	UpdateInterval string // raw provider value; units are provider-specific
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
	case strings.HasPrefix(msg, "unsupported protocol "):
		return strings.Trim(strings.TrimPrefix(msg, "unsupported protocol "), `"`)
	case strings.HasPrefix(msg, "unsupported scheme "):
		return strings.Trim(strings.TrimPrefix(msg, "unsupported scheme "), `"`)
	case strings.Contains(msg, "plugin"):
		return "shadowsocks-plugin"
	default:
		return "invalid-link"
	}
}

// DecodeBody normalises a subscription payload: plain text, base64, gzip,
// the base64:/gzip:/base64:gzip:/gzip:base64: prefixes, or raw gzip bytes.
func DecodeBody(raw []byte) (string, error) {
	data := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(data) == 0 {
		return "", fmt.Errorf("empty subscription body")
	}

	lower := strings.ToLower(string(data[:min(len(data), 24)]))
	switch {
	case strings.HasPrefix(lower, "base64:gzip:"):
		b, err := decodeBase64(data[len("base64:gzip:"):])
		if err != nil {
			return "", fmt.Errorf("invalid base64 subscription body")
		}
		b, err = gunzip(b)
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		return decodedBytesToText(b)
	case strings.HasPrefix(lower, "gzip:base64:"):
		b, err := gunzip(data[len("gzip:base64:"):])
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		text, err := decodeBase64String(string(b))
		if err != nil {
			return "", fmt.Errorf("invalid base64 subscription body")
		}
		return decodedBytesToText([]byte(text))
	case strings.HasPrefix(lower, "base64:"):
		b, err := decodeBase64(data[len("base64:"):])
		if err != nil {
			return "", fmt.Errorf("invalid base64 subscription body")
		}
		return decodedBytesToText(b)
	case strings.HasPrefix(lower, "gzip:"):
		b, err := gunzip(data[len("gzip:"):])
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		return maybeBase64Text(b)
	}
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		b, err := gunzip(data)
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		return maybeBase64Text(b)
	}
	return maybeBase64Text(data)
}

func decodedBytesToText(b []byte) (string, error) {
	if len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b {
		var err error
		b, err = gunzip(b)
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
	}
	text := strings.TrimSpace(string(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})))
	if text == "" {
		return "", fmt.Errorf("empty subscription body")
	}
	return text, nil
}

func maybeBase64Text(data []byte) (string, error) {
	text := strings.TrimSpace(string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})))
	if text == "" {
		return "", fmt.Errorf("empty subscription body")
	}
	if strings.Contains(text, "://") || strings.HasPrefix(text, "#") {
		return text, nil
	}
	if looksBase64(text) {
		if b, err := decodeBase64([]byte(text)); err == nil {
			return decodedBytesToText(b)
		}
	}
	return text, nil
}

func looksBase64(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '/', r == '-', r == '_', r == '=':
			n++
		default:
			return false
		}
	}
	return n > 0
}

func decodeBase64String(s string) (string, error) {
	b, err := decodeBase64([]byte(s))
	return string(b), err
}

func decodeBase64(data []byte) ([]byte, error) {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(data))
	if s == "" {
		return nil, fmt.Errorf("empty base64")
	}
	// Normalise URL-safe alphabet for decoders that only accept standard one.
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	s = strings.TrimRight(s, "=")
	encodings := []*base64.Encoding{
		base64.RawStdEncoding,
		base64.RawURLEncoding,
	}
	if pad := len(s) % 4; pad != 0 {
		if pad == 1 {
			return nil, fmt.Errorf("invalid base64 length")
		}
		s += strings.Repeat("=", 4-pad)
		encodings = []*base64.Encoding{base64.StdEncoding, base64.URLEncoding}
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("invalid base64")
}

func gunzip(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(out) > MaxBody {
		return nil, fmt.Errorf("decompressed subscription is too large")
	}
	return out, nil
}

// ParseUserInfo parses the Subscription-Userinfo header.
func ParseUserInfo(header string) (UserInfo, bool) {
	var ui UserInfo
	ok := false
	for _, part := range strings.Split(header, ";") {
		k, v, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "upload":
			ui.Upload, ok = n, true
		case "download":
			ui.Download, ok = n, true
		case "total":
			ui.Total, ok = n, true
		case "expire":
			ui.Expire, ok = n, true
		}
	}
	return ui, ok
}

func parseHeaders(h http.Header, meta *Meta) {
	if h == nil {
		return
	}
	if v := strings.TrimSpace(h.Get("Subscription-Userinfo")); v != "" {
		if ui, ok := ParseUserInfo(v); ok {
			meta.UserInfo = ui
			meta.HasUserInfo = true
		}
	}
	setMeta(&meta.ProfileTitle, decodeMaybeURL(h.Get("Profile-Title")))
	setMeta(&meta.SupportURL, decodeMaybeURL(h.Get("Support-Url")))
	setMeta(&meta.WebPageURL, decodeMaybeURL(h.Get("Profile-Web-Page-Url")))
	setMeta(&meta.AnnounceURL, decodeMaybeURL(h.Get("Announce-Url")))
	setMeta(&meta.Announce, decodeMaybeURL(h.Get("Announce")))
	if v := strings.TrimSpace(h.Get("Profile-Update-Interval")); v != "" && meta.UpdateInterval == "" {
		meta.UpdateInterval = v
	}
}

func parseMetaLine(line string, meta *Meta) {
	body := strings.TrimSpace(strings.TrimPrefix(line, "#"))
	k, v, found := strings.Cut(body, ":")
	if !found {
		return
	}
	v = decodeMaybeURL(v)
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "support-url":
		setMeta(&meta.SupportURL, v)
	case "announce-url":
		setMeta(&meta.AnnounceURL, v)
	case "announce":
		setMeta(&meta.Announce, v)
	case "profile-title":
		setMeta(&meta.ProfileTitle, v)
	case "profile-web-page-url":
		setMeta(&meta.WebPageURL, v)
	case "profile-update-interval":
		if meta.UpdateInterval == "" {
			meta.UpdateInterval = strings.TrimSpace(v)
		}
	}
}

func setMeta(dst *string, v string) {
	v = strings.TrimSpace(v)
	if v != "" {
		*dst = v
	}
}

func decodeMaybeURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(s), "base64:") {
		if b, err := decodeBase64([]byte(s[len("base64:"):])); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	if strings.Contains(s, "%") {
		if u, err := url.QueryUnescape(s); err == nil {
			return u
		}
	}
	return s
}

// ParseLink parses a single share link into a Server.
func ParseLink(line string) (Server, error) {
	line = strings.TrimSpace(line)
	idx := strings.Index(line, "://")
	if idx <= 0 {
		return Server{}, fmt.Errorf("invalid link")
	}
	scheme := strings.ToLower(line[:idx])
	switch scheme {
	case "vmess":
		return parseVMess(line[len("vmess://"):])
	case "ss":
		return parseShadowsocks(line)
	case "vless", "trojan", "hysteria2", "hy2", "socks", "socks5":
	default:
		return Server{}, fmt.Errorf("unsupported scheme %q", scheme)
	}

	u, err := url.Parse(line)
	if err != nil || u.Hostname() == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	q := queryMap(u.RawQuery)
	name := u.Fragment
	host := u.Hostname()

	switch scheme {
	case "vless":
		if u.User == nil {
			return Server{}, fmt.Errorf("invalid link")
		}
		id := u.User.Username()
		if strings.TrimSpace(id) == "" {
			return Server{}, fmt.Errorf("invalid link")
		}
		port, err := linkPort(u.Port(), 443)
		if err != nil {
			return Server{}, err
		}
		s := Server{
			Name: name, Address: host, Port: port, Protocol: "VLESS",
			UUID: id, Flow: q["flow"], Encryption: firstNonEmpty(q["encryption"], "none"),
			Network: firstNonEmpty(q["type"], "tcp"), Security: firstNonEmpty(q["security"], "none"),
			SNI: q["sni"], Fingerprint: q["fp"], PublicKey: q["pbk"], ShortID: q["sid"], SpiderX: q["spx"],
			Path: q["path"], Host: q["host"], ServiceName: q["servicename"], Authority: q["authority"],
			ALPN: q["alpn"], HeaderType: q["headertype"], XHTTPMode: q["mode"], XHTTPExtra: q["extra"],
			AllowInsecure: insecureValue(q["allowinsecure"]) || insecureValue(q["insecure"]),
		}
		return normalizeServer(s)
	case "trojan":
		pass := ""
		if u.User != nil {
			pass = u.User.Username()
		}
		if pass == "" {
			return Server{}, fmt.Errorf("invalid link")
		}
		port, err := linkPort(u.Port(), 443)
		if err != nil {
			return Server{}, err
		}
		s := Server{
			Name: name, Address: host, Port: port, Protocol: "TROJAN", Password: pass,
			Encryption: "none", Network: firstNonEmpty(q["type"], "tcp"),
			Security: firstNonEmpty(q["security"], "tls"),
			SNI:      q["sni"], Fingerprint: q["fp"], ALPN: q["alpn"], Path: q["path"], Host: q["host"],
			ServiceName: q["servicename"], Authority: q["authority"], HeaderType: q["headertype"],
			XHTTPMode: q["mode"], XHTTPExtra: q["extra"],
			AllowInsecure: insecureValue(q["allowinsecure"]) || insecureValue(q["insecure"]),
		}
		return normalizeServer(s)
	case "hysteria2", "hy2":
		auth := ""
		if u.User != nil {
			auth = u.User.Username()
			if pw, ok := u.User.Password(); ok {
				auth += ":" + pw
			}
		}
		port, err := linkPort(u.Port(), 443)
		if err != nil {
			return Server{}, err
		}
		obfs := q["obfs"]
		obfsPass := q["obfs-password"]
		alpn := firstNonEmpty(q["alpn"], "h3")
		finalmask := ""
		if obfs != "" {
			fm := map[string]any{
				"udp": []any{map[string]any{
					"type":     obfs,
					"settings": map[string]any{"password": obfsPass},
				}},
			}
			if b, err := json.Marshal(fm); err == nil {
				finalmask = string(b)
			}
		}
		s := Server{
			Name: name, Address: host, Port: port, Protocol: "HYSTERIA2", Password: auth,
			Encryption: "none", Network: "hysteria", Security: "tls", SNI: q["sni"], ALPN: alpn,
			Hy2Obfs: obfs, Hy2ObfsPass: obfsPass, Finalmask: finalmask,
			Hy2UpMbps: parseMbps(q["up"]), Hy2DownMbps: parseMbps(q["down"]),
			AllowInsecure: insecureValue(q["insecure"]) || insecureValue(q["allowinsecure"]),
		}
		return normalizeServer(s)
	case "socks", "socks5":
		user, pass := "", ""
		if u.User != nil {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		if scheme == "socks" && pass == "" && user != "" && !strings.Contains(user, ":") {
			if b, err := decodeBase64([]byte(user)); err == nil {
				if u2, p2, ok := strings.Cut(string(b), ":"); ok {
					user, pass = u2, p2
				}
			}
		}
		port, err := linkPort(u.Port(), 1080)
		if err != nil {
			return Server{}, err
		}
		s := Server{
			Name: name, Address: host, Port: port, Protocol: "SOCKS5",
			UUID: user, Password: pass, Encryption: "none", Network: "tcp", Security: "none",
		}
		return normalizeServer(s)
	}
	return Server{}, fmt.Errorf("invalid link")
}

func parseVMess(body string) (Server, error) {
	decoded, err := decodeBase64([]byte(strings.TrimSpace(body)))
	if err != nil {
		return Server{}, fmt.Errorf("invalid link")
	}
	dec := json.NewDecoder(bytes.NewReader(decoded))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return Server{}, fmt.Errorf("invalid link")
	}
	str := func(keys ...string) string {
		for _, k := range keys {
			v, ok := m[k]
			if !ok || v == nil {
				continue
			}
			switch x := v.(type) {
			case string:
				if strings.TrimSpace(x) != "" {
					return strings.TrimSpace(x)
				}
			case json.Number:
				return x.String()
			case float64:
				return strconv.FormatFloat(x, 'f', -1, 64)
			case bool:
				if x {
					return "1"
				}
			}
		}
		return ""
	}
	address := str("add")
	if address == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	port, err := linkPort(str("port"), 443)
	if err != nil {
		return Server{}, err
	}
	id := str("id")
	if id == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	aid, _ := strconv.Atoi(str("aid"))
	netw := strings.ToLower(str("net", "network"))
	sec := strings.ToLower(str("tls"))
	if sec == "" || sec == "none" {
		sec = "none"
	}
	path := str("path")
	service := ""
	if netw == "grpc" {
		service = path
		path = ""
	}
	s := Server{
		Name: str("ps"), Address: address, Port: port, Protocol: "VMESS",
		UUID: id, AlterID: aid, Method: firstNonEmpty(str("scy", "security"), "auto"),
		Encryption: "none", Network: firstNonEmpty(netw, "tcp"), Security: sec,
		SNI: str("sni"), Fingerprint: str("fp"), ALPN: str("alpn"),
		Host: str("host"), Path: path, ServiceName: service, HeaderType: str("type"),
		AllowInsecure: insecureValue(str("allowInsecure", "insecure")),
	}
	return normalizeServer(s)
}

func parseShadowsocks(line string) (Server, error) {
	raw := line[len("ss://"):]
	name := ""
	if i := strings.Index(raw, "#"); i >= 0 {
		name, _ = url.PathUnescape(raw[i+1:])
		raw = raw[:i]
	}
	query := ""
	if i := strings.Index(raw, "?"); i >= 0 {
		query = raw[i+1:]
		raw = raw[:i]
	}
	raw = strings.TrimSuffix(raw, "/")
	q := queryMap(query)
	if q["plugin"] != "" {
		return Server{}, fmt.Errorf("shadowsocks plugin is not supported")
	}

	var method, password, hostport string
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		userinfo := raw[:at]
		hostport = raw[at+1:]
		ui, err := url.PathUnescape(userinfo)
		if err != nil {
			ui = userinfo
		}
		if !strings.Contains(ui, ":") {
			if b, err := decodeBase64([]byte(ui)); err == nil {
				ui = string(b)
			}
		}
		m, p, ok := strings.Cut(ui, ":")
		if !ok {
			return Server{}, fmt.Errorf("invalid link")
		}
		method, password = m, p
	} else {
		b, err := decodeBase64([]byte(raw))
		if err != nil {
			return Server{}, fmt.Errorf("invalid link")
		}
		ui := strings.TrimSpace(string(b))
		at := strings.LastIndex(ui, "@")
		if at < 0 {
			return Server{}, fmt.Errorf("invalid link")
		}
		m, p, ok := strings.Cut(ui[:at], ":")
		if !ok {
			return Server{}, fmt.Errorf("invalid link")
		}
		method, password = m, p
		hostport = ui[at+1:]
	}
	if i := strings.IndexAny(hostport, "/?"); i >= 0 {
		hostport = hostport[:i]
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return Server{}, fmt.Errorf("invalid link")
	}
	port, err := linkPort(portStr, 0)
	if err != nil {
		return Server{}, err
	}
	method = strings.TrimSpace(method)
	password = strings.TrimSpace(password)
	if method == "" || password == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	s := Server{
		Name: name, Address: host, Port: port, Protocol: "SHADOWSOCKS",
		Method: method, Password: password, Encryption: "none", Network: "tcp", Security: "none",
	}
	return normalizeServer(s)
}

func normalizeServer(s Server) (Server, error) {
	s.Protocol = strings.ToUpper(strings.TrimSpace(s.Protocol))
	s.Address = strings.TrimSpace(strings.Trim(s.Address, "[]"))
	if s.Address == "" || s.Port < 1 || s.Port > 65535 {
		return Server{}, fmt.Errorf("invalid link")
	}
	s.Network = strings.ToLower(strings.TrimSpace(s.Network))
	switch s.Network {
	case "", "tcp", "raw":
		if s.Protocol == "HYSTERIA2" {
			s.Network = "hysteria"
		} else {
			s.Network = "tcp"
		}
	case "splithttp":
		s.Network = "xhttp"
	}
	s.Security = strings.ToLower(strings.TrimSpace(s.Security))
	if s.Security == "" || s.Security == "none" {
		switch s.Protocol {
		case "TROJAN", "HYSTERIA2":
			s.Security = "tls"
		default:
			s.Security = "none"
		}
	}
	if strings.TrimSpace(s.Encryption) == "" {
		s.Encryption = "none"
	}
	s.Name = cleanName(s.Name, s.Address, s.Port)
	if s.SNI != "" {
		s.SNI = strings.TrimSpace(s.SNI)
	}
	return s, nil
}

func cleanName(name, address string, port int) string {
	name = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" {
		return net.JoinHostPort(address, strconv.Itoa(port))
	}
	return name
}

func linkPort(raw string, def int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if def > 0 {
			return def, nil
		}
		return 0, fmt.Errorf("invalid link")
	}
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("invalid link")
	}
	return p, nil
}

func queryMap(rawQuery string) map[string]string {
	vals, _ := url.ParseQuery(rawQuery)
	m := make(map[string]string, len(vals))
	for k, v := range vals {
		if len(v) > 0 {
			m[strings.ToLower(k)] = v[0]
		}
	}
	return m
}

func insecureValue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	}
	return false
}

func parseMbps(v string) int {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return 0
	}
	end := 0
	for end < len(v) && (v[end] >= '0' && v[end] <= '9' || v[end] == '.') {
		end++
	}
	if end == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(v[:end], 64)
	if err != nil {
		return 0
	}
	unit := strings.TrimSpace(v[end:])
	switch {
	case strings.HasPrefix(unit, "gbps"), strings.HasPrefix(unit, "gb"):
		f *= 1000
	case strings.HasPrefix(unit, "kbps"), strings.HasPrefix(unit, "kb"):
		f /= 1000
	}
	if f < 0 {
		return 0
	}
	return int(f + 0.5)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
