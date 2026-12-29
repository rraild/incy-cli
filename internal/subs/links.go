package subs

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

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
