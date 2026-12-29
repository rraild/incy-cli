package subs_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"incy-cli/internal/bridge"
	"incy-cli/internal/subs"
)

func TestParseLinksAndBuildConfigs(t *testing.T) {
	extra := url.QueryEscape(`{"xPaddingBytes":"100-200"}`)
	links := []string{
		"vless://11111111-1111-4111-8111-111111111111@example.test:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=reality.example.test&fp=firefox&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=0123456789abcdef&spx=%2F&type=tcp#Reality",
		"vless://22222222-2222-4222-8222-222222222222@example.test:443?encryption=none&security=tls&sni=xhttp.example.test&type=xhttp&mode=packet-up&host=cdn.example.test&path=%2Fx&alpn=h2&extra=" + extra + "#XHTTP",
		"hy2://hypass@example.test:443?obfs=salamander&obfs-password=maskpass&sni=hy.example.test&alpn=h3&up=100&down=500#Hy2",
		"trojan://trpass@example.test:443?sni=tr.example.test&type=tcp#Trojan",
		"ss://" + b64("aes-256-gcm:sspass") + "@example.test:8388#SS",
		"vmess://" + b64(`{"v":"2","ps":"VMess","add":"example.test","port":"443","id":"33333333-3333-4333-8333-333333333333","aid":"0","scy":"auto","net":"ws","type":"none","host":"ws.example.test","path":"/ws","tls":"tls","sni":"vm.example.test"}`),
		"socks5://suser:spass@example.test:1080#Socks",
	}
	for _, link := range links {
		srv, err := subs.ParseLink(link)
		if err != nil {
			t.Fatalf("%s: %v", strings.SplitN(link, "://", 2)[0], err)
		}
		full, err := subs.BuildFullConfig(srv)
		if err != nil {
			t.Fatalf("%s: %v", srv.Name, err)
		}
		if _, err := bridge.BuildConfig(full, bridge.MinimalServer{}, bridge.Options{SocksPort: 10808, HTTPPort: 10809}); err != nil {
			t.Fatalf("%s: BuildConfig: %v", srv.Name, err)
		}
		var cfg map[string]any
		if err := json.Unmarshal([]byte(full), &cfg); err != nil {
			t.Fatalf("%s: invalid JSON: %v", srv.Name, err)
		}
		checkBaseConfig(t, srv.Name, cfg)
		switch srv.Protocol {
		case "VLESS":
			out := firstOutbound(t, cfg)
			settings := out["settings"].(map[string]any)
			if settings["address"] != "example.test" || settings["port"].(float64) != 443 {
				t.Fatalf("vless settings: %#v", settings)
			}
			stream := out["streamSettings"].(map[string]any)
			if srv.Security == "reality" {
				if settings["flow"] != "xtls-rprx-vision" || settings["encryption"] != "none" {
					t.Fatalf("vless reality settings: %#v", settings)
				}
				rs := stream["realitySettings"].(map[string]any)
				if rs["serverName"] != "reality.example.test" || rs["fingerprint"] != "firefox" ||
					rs["publicKey"] != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" || rs["shortId"] != "0123456789abcdef" ||
					rs["mldsa65Verify"] != "" {
					t.Fatalf("realitySettings: %#v", rs)
				}
				if stream["network"] != "tcp" || stream["security"] != "reality" {
					t.Fatalf("stream: %#v", stream)
				}
			} else {
				if stream["network"] != "xhttp" || stream["security"] != "tls" {
					t.Fatalf("stream: %#v", stream)
				}
				xs := stream["xhttpSettings"].(map[string]any)
				if xs["mode"] != "packet-up" || xs["host"] != "cdn.example.test" || xs["path"] != "/x" || xs["xPaddingBytes"] != "100-200" {
					t.Fatalf("xhttpSettings: %#v", xs)
				}
				alpn := stream["tlsSettings"].(map[string]any)["alpn"].([]any)
				if len(alpn) != 1 || alpn[0] != "h2" {
					t.Fatalf("alpn: %#v", stream["tlsSettings"])
				}
			}
		case "HYSTERIA2":
			out := firstOutbound(t, cfg)
			if out["protocol"] != "hysteria" {
				t.Fatalf("hy2 protocol: %v", out["protocol"])
			}
			stream := out["streamSettings"].(map[string]any)
			hs := stream["hysteriaSettings"].(map[string]any)
			if hs["auth"] != "hypass" || hs["version"].(float64) != 2 || hs["udpIdleTimeout"].(float64) != 60 {
				t.Fatalf("hysteriaSettings: %#v", hs)
			}
			ts := stream["tlsSettings"].(map[string]any)
			if ts["serverName"] != "hy.example.test" {
				t.Fatalf("tlsSettings: %#v", ts)
			}
			fm := stream["finalmask"].(map[string]any)["udp"].([]any)[0].(map[string]any)
			if fm["type"] != "salamander" || fm["settings"].(map[string]any)["password"] != "maskpass" {
				t.Fatalf("finalmask: %#v", stream["finalmask"])
			}
		case "TROJAN":
			out := firstOutbound(t, cfg)
			settings := out["settings"].(map[string]any)
			if out["protocol"] != "trojan" || settings["address"] != "example.test" ||
				settings["port"].(float64) != 443 || settings["password"] != "trpass" || settings["level"].(float64) != 8 {
				t.Fatalf("trojan: %#v", out)
			}
			if _, hasServers := settings["servers"]; hasServers {
				t.Fatalf("trojan uses unexpected servers wrapper: %#v", settings)
			}
			stream := out["streamSettings"].(map[string]any)
			if stream["tlsSettings"].(map[string]any)["serverName"] != "tr.example.test" {
				t.Fatalf("tls: %#v", stream)
			}
		case "SHADOWSOCKS":
			out := firstOutbound(t, cfg)
			settings := out["settings"].(map[string]any)
			if out["protocol"] != "shadowsocks" || settings["method"] != "aes-256-gcm" || settings["password"] != "sspass" {
				t.Fatalf("ss: %#v", out)
			}
		case "VMESS":
			out := firstOutbound(t, cfg)
			settings := out["settings"].(map[string]any)
			if out["protocol"] != "vmess" || settings["id"] != "33333333-3333-4333-8333-333333333333" ||
				settings["security"] != "auto" || settings["level"].(float64) != 8 {
				t.Fatalf("vmess: %#v", out)
			}
			ws := out["streamSettings"].(map[string]any)["wsSettings"].(map[string]any)
			if ws["path"] != "/ws" || ws["headers"].(map[string]any)["Host"] != "ws.example.test" {
				t.Fatalf("wsSettings: %#v", ws)
			}
		case "SOCKS5":
			out := firstOutbound(t, cfg)
			settings := out["settings"].(map[string]any)
			if out["protocol"] != "socks" || settings["address"] != "example.test" || settings["port"].(float64) != 1080 ||
				settings["user"] != "suser" || settings["pass"] != "spass" {
				t.Fatalf("socks: %#v", out)
			}
			if _, hasStream := out["streamSettings"]; hasStream {
				t.Fatalf("socks has streamSettings: %#v", out)
			}
		}
	}
}

func checkBaseConfig(t *testing.T, name string, cfg map[string]any) {
	t.Helper()
	out := firstOutbound(t, cfg)
	if out["tag"] != "proxy" {
		t.Fatalf("%s: proxy tag: %#v", name, out["tag"])
	}
	outs := cfg["outbounds"].([]any)
	if len(outs) != 3 {
		t.Fatalf("%s: outbounds: %d", name, len(outs))
	}
	dns := cfg["dns"].(map[string]any)
	if dns["tag"] != "dns_out" {
		t.Fatalf("%s: dns tag: %#v", name, dns["tag"])
	}
	servers := dns["servers"].([]any)
	if servers[0].(map[string]any)["address"] != "https://77.88.8.8/dns-query" ||
		servers[1].(map[string]any)["address"] != "https://8.8.8.8/dns-query" {
		t.Fatalf("%s: dns servers: %#v", name, servers)
	}
	routing := cfg["routing"].(map[string]any)
	if routing["domainStrategy"] != "IPIfNonMatch" || len(routing["rules"].([]any)) != 5 {
		t.Fatalf("%s: routing: %#v", name, routing)
	}
	ib := cfg["inbounds"].([]any)
	if len(ib) != 2 || ib[0].(map[string]any)["listen"] != "127.0.0.1" || ib[1].(map[string]any)["listen"] != "127.0.0.1" {
		t.Fatalf("%s: inbounds: %#v", name, ib)
	}
	if _, ok := cfg["remarks"]; !ok {
		t.Fatalf("%s: no remarks", name)
	}
}

func firstOutbound(t *testing.T, cfg map[string]any) map[string]any {
	t.Helper()
	outs, ok := cfg["outbounds"].([]any)
	if !ok || len(outs) == 0 {
		t.Fatalf("outbounds missing")
	}
	return outs[0].(map[string]any)
}
