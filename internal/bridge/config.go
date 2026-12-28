package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func statFile(p string) (os.FileInfo, error) { return os.Stat(p) }

// StripInbounds removes the "inbounds" section from an xray config JSON.
//
// Ping probes spin up a second core instance inside the process; if the
// config still carries inbounds, that instance tries to bind the same
// ports the running core (or the GUI) already owns and dies with
// WSAEADDRINUSE (os error 10048) — surfacing as a flat 10000ms result.
// A ping only needs outbounds/routing/dns, so the inbounds go.
// On parse failure the original string is returned unchanged.
func StripInbounds(cfgJSON string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(cfgJSON), &m); err != nil {
		return cfgJSON
	}
	delete(m, "inbounds")
	b, err := json.Marshal(m)
	if err != nil {
		return cfgJSON
	}
	return string(b)
}

// MinimalServer carries the columns needed to synthesise a config when a
// server has no stored fullConfigJson.
type MinimalServer struct {
	Name     string
	Address  string
	Port     int
	UUID     string
	Password string
	Method   string
	Flow     string
	Network  string
	Security string
	SNI      string
	Finger   string
	PubKey   string
	ShortID  string
	Path     string
	Host     string
	Service  string
	Mode     string // xhttpMode
	Protocol string
}

// BuildConfig takes a server's stored xray config (fullConfigJson) and
// adapts it for CLI use: dedicated inbound ports, optional logging.
//
// Servers imported by the app carry a complete config (outbounds, DNS,
// routing rules and socks/http inbounds). When a server has no stored
// config, BuildConfig synthesises a minimal one from the row columns.
func BuildConfig(fullConfigJSON string, srv MinimalServer, opts Options) (string, error) {
	var cfg map[string]any
	if fullConfigJSON != "" {
		if err := json.Unmarshal([]byte(fullConfigJSON), &cfg); err != nil {
			return "", fmt.Errorf("parse stored config: %w", err)
		}
	} else {
		built, err := buildFromRow(srv)
		if err != nil {
			return "", err
		}
		cfg = built
	}

	if cfg == nil {
		return "", fmt.Errorf("empty config")
	}
	if err := rebindInbounds(cfg, opts); err != nil {
		return "", err
	}

	if opts.TUN {
		if err := configureTUN(cfg); err != nil {
			return "", err
		}
	}
	log := map[string]any{}

	if opts.LogLevel != "" {
		log["loglevel"] = opts.LogLevel
	}
	if opts.LogPath != "" {
		log["error"] = opts.LogPath
	}
	if len(log) > 0 {
		cfg["log"] = log
	}

	out, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func rebindInbounds(cfg map[string]any, opts Options) error {
	if opts.SocksPort < 1 || opts.SocksPort > 65535 || opts.HTTPPort < 1 || opts.HTTPPort > 65535 || opts.HTTPPort == opts.SocksPort {
		return fmt.Errorf("expected two distinct proxy ports in range 1–65535")
	}
	// Retain routing tags and sniffing, but never inherit app credentials,
	// extra listeners or non-loopback binds from the imported profile.
	socks := map[string]any{"tag": "mixed", "protocol": "socks", "listen": "127.0.0.1", "port": opts.SocksPort,
		"settings": map[string]any{"auth": "noauth", "udp": true, "userLevel": 8}}
	http := map[string]any{"tag": "http", "protocol": "http", "listen": "127.0.0.1", "port": opts.HTTPPort, "settings": map[string]any{}}
	list, _ := cfg["inbounds"].([]any)
	for _, item := range list {
		ib, _ := item.(map[string]any)
		var dst map[string]any
		switch ib["protocol"] {
		case "socks", "mixed":
			dst = socks
		case "http":
			dst = http
		default:
			continue
		}
		for _, key := range []string{"tag", "sniffing"} {
			if v, ok := ib[key]; ok {
				dst[key] = v
			}
		}
	}
	cfg["inbounds"] = []any{socks, http}
	return nil
}

// buildFromRow synthesises a compact xray config for servers without a
// stored fullConfigJson (manual servers added outside the app).
func buildFromRow(srv MinimalServer) (map[string]any, error) {
	proto := strings.ToUpper(srv.Protocol)
	outbound := map[string]any{"tag": "proxy"}
	stream := map[string]any{"network": lowerNetwork(srv.Network)}

	switch proto {
	case "VLESS":
		set := map[string]any{
			"address":    srv.Address,
			"port":       srv.Port,
			"id":         srv.UUID,
			"flow":       srv.Flow,
			"level":      8,
			"encryption": "none",
		}
		outbound["protocol"] = "vless"
		outbound["settings"] = map[string]any{"vnext": []any{set}}
		switch strings.ToLower(srv.Security) {
		case "reality":
			rs := map[string]any{
				"serverName":  firstNonEmpty(srv.SNI, srv.Address),
				"fingerprint": firstNonEmpty(srv.Finger, "chrome"),
				"publicKey":   srv.PubKey,
				"shortId":     srv.ShortID,
			}
			if srv.Service != "" {
				rs["sparse"] = map[string]any{}
			}
			stream["security"] = "reality"
			stream["realitySettings"] = rs
		case "tls":
			stream["security"] = "tls"
			stream["tlsSettings"] = map[string]any{"serverName": firstNonEmpty(srv.SNI, srv.Address)}
		}
	case "TROJAN":
		outbound["protocol"] = "trojan"
		outbound["settings"] = map[string]any{"servers": []any{map[string]any{
			"address":  srv.Address,
			"port":     srv.Port,
			"password": srv.Password,
			"level":    8,
		}}}
		stream["security"] = "tls"
		stream["tlsSettings"] = map[string]any{"serverName": firstNonEmpty(srv.SNI, srv.Address)}
	case "SHADOWSOCKS", "SS":
		outbound["protocol"] = "shadowsocks"
		outbound["settings"] = map[string]any{"servers": []any{map[string]any{
			"address":  srv.Address,
			"port":     srv.Port,
			"method":   srv.Method,
			"password": srv.Password,
			"level":    8,
		}}}
	case "HYSTERIA2", "HY2":
		outbound["protocol"] = "hysteria"
		outbound["settings"] = map[string]any{
			"address": srv.Address,
			"port":    srv.Port,
			"version": 2,
		}
		stream["network"] = "hysteria"
		stream["security"] = "tls"
		stream["tlsSettings"] = map[string]any{
			"alpn":       []any{"h3"},
			"serverName": firstNonEmpty(srv.SNI, srv.Address),
		}
		stream["hysteriaSettings"] = map[string]any{
			"auth":           srv.Password,
			"udpIdleTimeout": 60,
		}
	case "SOCKS5", "SOCKS":
		auth := "noauth"
		s := map[string]any{"address": srv.Address, "port": srv.Port, "level": 8}
		if srv.Password != "" {
			auth = "password"
			s["users"] = []any{map[string]any{"user": srv.UUID, "pass": srv.Password}}
		}
		outbound["protocol"] = "socks"
		outbound["settings"] = map[string]any{"servers": []any{s}}
		_ = auth
	default:
		return nil, fmt.Errorf("server %q: protocol %q has no stored config and no CLI fallback", srv.Name, srv.Protocol)
	}

	// Transport settings (ws/xhttp/grpc headers etc.) when present on the row.
	switch lowerNetwork(srv.Network) {
	case "ws":
		ws := map[string]any{"path": firstNonEmpty(srv.Path, "/")}
		if srv.Host != "" {
			ws["headers"] = map[string]any{"Host": srv.Host}
		}
		stream["wsSettings"] = ws
	case "xhttp", "splithttp":
		stream["xhttpSettings"] = map[string]any{
			"path": firstNonEmpty(srv.Path, "/"),
			"mode": firstNonEmpty(srv.Mode, "auto"),
			"host": srv.Host,
		}
	case "grpc":
		stream["grpcSettings"] = map[string]any{"serviceName": srv.Service}
	}
	outbound["streamSettings"] = stream

	return map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"outbounds": []any{
			outbound,
			map[string]any{"tag": "direct", "protocol": "freedom", "settings": map[string]any{}},
			map[string]any{"tag": "block", "protocol": "blackhole", "settings": map[string]any{"response": map[string]any{"type": "http"}}},
		},
		"routing": map[string]any{
			"domainStrategy": "IPIfNonMatch",
			"rules": []any{
				map[string]any{"type": "field", "ip": []any{"geoip:private"}, "outboundTag": "direct"},
				map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "proxy"},
			},
		},
		"dns": map[string]any{
			"servers":       []any{map[string]any{"address": "1.1.1.1", "rawIP": nil}},
			"queryStrategy": "UseIP",
		},
	}, nil
}

func lowerNetwork(n string) string {
	if n == "" {
		return "tcp"
	}
	return strings.ToLower(n)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
