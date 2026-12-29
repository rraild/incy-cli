package subs

import (
	"encoding/json"
	"fmt"
	"strings"
)

var (
	blockDomains = []any{
		"geosite:win-spy", "geosite:torrent", "geosite:category-ads",
		"domain:doubleclick.net", "domain:googlesyndication.com",
	}
	proxyDomains = []any{
		"geosite:google-play", "geosite:github", "geosite:twitch-ads",
		"geosite:youtube", "geosite:telegram",
	}
	directDomains = []any{
		"geosite:private", "geosite:category-ru", "geosite:whitelist",
		"geosite:microsoft", "geosite:apple", "geosite:epicgames", "geosite:riot",
		"geosite:escapefromtarkov", "geosite:steam", "geosite:twitch",
		"geosite:pinterest", "geosite:faceit",
		`regexp:(?i)\.ru\.?$`, `regexp:(?i)yandex`,
	}
	directIPs = []any{"geoip:private", "geoip:direct"}
)

// BuildFullConfig synthesises a complete standalone Xray config for a server
// parsed from a subscription, matching the structure the desktop app stores
// in servers.fullConfigJson.
func BuildFullConfig(s Server) (string, error) {
	norm, err := normalizeServer(s)
	if err != nil {
		return "", fmt.Errorf("invalid server %q: %w", s.Name, err)
	}
	s = norm

	out, err := buildOutbound(s)
	if err != nil {
		return "", err
	}

	cfg := map[string]any{
		"log":    map[string]any{"loglevel": "warning"},
		"stats":  map[string]any{},
		"policy": policyTemplate(),
		"dns":    dnsTemplate(),
		"inbounds": []any{
			map[string]any{
				"tag": "mixed", "protocol": "socks", "listen": "127.0.0.1", "port": 10808,
				"settings": map[string]any{"auth": "noauth", "udp": true, "userLevel": 8},
				"sniffing": map[string]any{"enabled": true, "destOverride": []any{"http", "tls", "quic", "fakedns"}},
			},
			map[string]any{
				"tag": "http", "protocol": "http", "listen": "127.0.0.1", "port": 10809,
				"settings": map[string]any{"userLevel": 8},
			},
		},
		"outbounds": []any{
			out,
			map[string]any{"tag": "direct", "protocol": "freedom", "settings": map[string]any{"redirect": ""}},
			map[string]any{"tag": "block", "protocol": "blackhole", "settings": map[string]any{"response": map[string]any{"type": "http"}}},
		},
		"routing": routingTemplate(),
		"remarks": s.Name,
	}

	b, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// GatewayOutbound builds only the authenticated outbound. The headless
// gateway must never inherit Desktop's direct routes or geodata requirements.
func GatewayOutbound(address string, port int, password, sni string) (map[string]any, error) {
	s, err := normalizeServer(Server{Protocol: "HYSTERIA2", Address: address, Port: port, Password: password, SNI: sni})
	if err != nil || password == "" {
		return nil, fmt.Errorf("invalid Hysteria2 server, port or password")
	}
	return buildOutbound(s)
}

func buildOutbound(s Server) (map[string]any, error) {
	switch s.Protocol {
	case "VLESS":
		settings := map[string]any{
			"address":    s.Address,
			"port":       s.Port,
			"id":         s.UUID,
			"level":      8,
			"encryption": firstNonEmpty(s.Encryption, "none"),
		}
		if s.Flow != "" {
			settings["flow"] = s.Flow
		}
		return map[string]any{
			"tag": "proxy", "protocol": "vless",
			"settings":       settings,
			"streamSettings": buildStream(s),
		}, nil
	case "TROJAN":
		return map[string]any{
			"tag": "proxy", "protocol": "trojan",
			"settings": map[string]any{
				"address": s.Address, "port": s.Port, "password": s.Password, "level": 8,
			},
			"streamSettings": buildStream(s),
		}, nil
	case "SHADOWSOCKS":
		out := map[string]any{
			"tag": "proxy", "protocol": "shadowsocks",
			"settings": map[string]any{
				"address": s.Address, "port": s.Port,
				"method": firstNonEmpty(s.Method, "aes-256-gcm"), "password": s.Password, "level": 8,
			},
		}
		if s.Network != "tcp" || s.Security != "none" {
			out["streamSettings"] = buildStream(s)
		}
		return out, nil
	case "HYSTERIA2":
		ts := map[string]any{"serverName": firstNonEmpty(s.SNI, s.Address)}
		alpn := splitALPN(firstNonEmpty(s.ALPN, "h3"))
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		ts["alpn"] = alpn
		if s.AllowInsecure {
			ts["allowInsecure"] = true
		}
		stream := map[string]any{
			"network":          "hysteria",
			"security":         "tls",
			"tlsSettings":      ts,
			"hysteriaSettings": map[string]any{"version": 2, "auth": s.Password, "udpIdleTimeout": 60},
		}
		if s.Finalmask != "" {
			var fm any
			if json.Unmarshal([]byte(s.Finalmask), &fm) == nil && fm != nil {
				stream["finalmask"] = fm
			}
		}
		return map[string]any{
			"tag": "proxy", "protocol": "hysteria",
			"settings":       map[string]any{"address": s.Address, "port": s.Port, "version": 2},
			"streamSettings": stream,
		}, nil
	case "VMESS":
		return map[string]any{
			"tag": "proxy", "protocol": "vmess",
			"settings": map[string]any{
				"address": s.Address, "port": s.Port, "id": s.UUID,
				"security": firstNonEmpty(s.Method, "auto"), "level": 8,
			},
			"streamSettings": buildStream(s),
		}, nil
	case "SOCKS5":
		settings := map[string]any{"address": s.Address, "port": s.Port}
		if s.UUID != "" {
			settings["user"] = s.UUID
			settings["pass"] = s.Password
		}
		return map[string]any{
			"tag": "proxy", "protocol": "socks",
			"settings": settings,
		}, nil
	default:
		return nil, fmt.Errorf("server %q: protocol %q has no config builder", s.Name, s.Protocol)
	}
}

func buildStream(s Server) map[string]any {
	stream := map[string]any{"network": s.Network, "security": s.Security}
	switch s.Network {
	case "tcp", "":
		stream["network"] = "tcp"
		header := map[string]any{"type": firstNonEmpty(s.HeaderType, "none")}
		if strings.EqualFold(s.HeaderType, "http") {
			req := map[string]any{
				"path": []any{firstNonEmpty(s.Path, "/")},
			}
			if s.Host != "" {
				req["headers"] = map[string]any{"Host": []any{s.Host}}
			}
			header["request"] = req
		}
		stream["tcpSettings"] = map[string]any{"header": header}
	case "ws":
		ws := map[string]any{"path": firstNonEmpty(s.Path, "/")}
		if s.Host != "" {
			ws["headers"] = map[string]any{"Host": s.Host}
		}
		stream["wsSettings"] = ws
	case "xhttp":
		xs := map[string]any{
			"path": firstNonEmpty(s.Path, "/"),
			"mode": firstNonEmpty(s.XHTTPMode, "auto"),
		}
		if s.Host != "" {
			xs["host"] = s.Host
		}
		if s.XHTTPExtra != "" {
			var extra map[string]any
			if json.Unmarshal([]byte(s.XHTTPExtra), &extra) == nil {
				for k, v := range extra {
					xs[k] = v
				}
			}
		}
		stream["xhttpSettings"] = xs
	case "grpc":
		gs := map[string]any{"serviceName": s.ServiceName}
		if s.Authority != "" {
			gs["authority"] = s.Authority
		}
		stream["grpcSettings"] = gs
	case "httpupgrade":
		hs := map[string]any{"path": firstNonEmpty(s.Path, "/")}
		if s.Host != "" {
			hs["host"] = s.Host
		}
		stream["httpupgradeSettings"] = hs
	case "http", "h2":
		hs := map[string]any{"path": firstNonEmpty(s.Path, "/")}
		if s.Host != "" {
			hs["host"] = []any{s.Host}
		}
		stream["httpSettings"] = hs
	case "kcp":
		stream["kcpSettings"] = map[string]any{"header": map[string]any{"type": firstNonEmpty(s.HeaderType, "none")}}
	case "quic":
		stream["quicSettings"] = map[string]any{
			"security": firstNonEmpty(s.Authority, "none"),
			"header":   map[string]any{"type": firstNonEmpty(s.HeaderType, "none")},
		}
	}

	switch s.Security {
	case "reality":
		stream["realitySettings"] = map[string]any{
			"show":          false,
			"fingerprint":   firstNonEmpty(s.Fingerprint, "chrome"),
			"serverName":    firstNonEmpty(s.SNI, s.Address),
			"publicKey":     s.PublicKey,
			"shortId":       s.ShortID,
			"spiderX":       firstNonEmpty(s.SpiderX, "/"),
			"mldsa65Verify": "",
		}
	case "tls":
		ts := map[string]any{"serverName": firstNonEmpty(s.SNI, s.Address)}
		if alpn := splitALPN(s.ALPN); len(alpn) > 0 {
			ts["alpn"] = alpn
		}
		if s.Fingerprint != "" {
			ts["fingerprint"] = s.Fingerprint
		}
		if s.AllowInsecure {
			ts["allowInsecure"] = true
		}
		stream["tlsSettings"] = ts
	}
	return stream
}

func splitALPN(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func routingTemplate() map[string]any {
	return map[string]any{
		"domainStrategy": "IPIfNonMatch",
		"rules": []any{
			map[string]any{"type": "field", "domain": blockDomains, "outboundTag": "block"},
			map[string]any{"type": "field", "domain": proxyDomains, "outboundTag": "proxy"},
			map[string]any{"type": "field", "domain": directDomains, "outboundTag": "direct"},
			map[string]any{"type": "field", "ip": directIPs, "outboundTag": "direct"},
			map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "proxy"},
		},
	}
}

func dnsTemplate() map[string]any {
	return map[string]any{
		"hosts": map[string]any{
			"lkfl2.nalog.ru": "213.24.64.175",
			"lknpd.nalog.ru": "213.24.64.181",
		},
		"queryStrategy": "UseIP",
		"servers": []any{
			map[string]any{"address": "https://77.88.8.8/dns-query", "domains": directDomains},
			map[string]any{"address": "https://8.8.8.8/dns-query", "skipFallback": false},
		},
		"tag": "dns_out",
	}
}

func policyTemplate() map[string]any {
	return map[string]any{
		"levels": map[string]any{
			"8": map[string]any{"connIdle": 300, "downlinkOnly": 1, "handshake": 4, "uplinkOnly": 1},
		},
		"system": map[string]any{
			"statsOutboundDownlink": true,
			"statsOutboundUplink":   true,
		},
	}
}
