package subs_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"incy-cli/internal/bridge"
	"incy-cli/internal/subs"
)

func gz(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

const sampleLinks = `vless://11111111-1111-4111-8111-111111111111@example.test:443?encryption=none&security=tls&sni=example.test&type=tcp#First
trojan://secret@example.test:443?sni=example.test#Second
wireguard://key@example.test:51820#Unsupported
http://example.test/not-a-node
`

func TestDecodeBodyFormats(t *testing.T) {
	cases := []struct {
		name string
		body []byte
		want string
	}{
		{"plain", []byte(sampleLinks), sampleLinks},
		{"base64 padded", []byte(b64(sampleLinks)), sampleLinks},
		{"base64 unpadded", []byte(base64.RawStdEncoding.EncodeToString([]byte(sampleLinks))), sampleLinks},
		{"base64 url", []byte(base64.RawURLEncoding.EncodeToString([]byte(sampleLinks))), sampleLinks},
		{"base64 prefix", []byte("base64:" + b64(sampleLinks)), sampleLinks},
		{"gzip bytes", gz(t, []byte(sampleLinks)), sampleLinks},
		{"gzip prefix", append([]byte("gzip:"), gz(t, []byte(sampleLinks))...), sampleLinks},
		{"base64:gzip:", append([]byte("base64:gzip:"), []byte(b64(string(gz(t, []byte(sampleLinks)))))...), sampleLinks},
		{"gzip:base64:", append([]byte("gzip:base64:"), gz(t, []byte(b64(sampleLinks)))...), sampleLinks},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := subs.DecodeBody(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(got) != strings.TrimSpace(tc.want) {
				t.Fatalf("got %q", got)
			}
		})
	}
	if _, err := subs.DecodeBody(nil); err == nil {
		t.Fatal("empty body accepted")
	}
	if _, err := subs.DecodeBody([]byte("base64:!!!")); err == nil {
		t.Fatal("bad base64 accepted")
	}
}

func TestParseUserInfo(t *testing.T) {
	ui, ok := subs.ParseUserInfo("upload=100; download=200; total=500; expire=1800000000")
	if !ok || ui.Upload != 100 || ui.Download != 200 || ui.Total != 500 || ui.Expire != 1800000000 {
		t.Fatalf("unexpected %+v %v", ui, ok)
	}
	if _, ok := subs.ParseUserInfo("garbage"); ok {
		t.Fatal("garbage parsed as userinfo")
	}
}

func TestParseResponseMetaAndSkips(t *testing.T) {
	body := "#profile-title: base64:" + b64("My Provider") + "\n" +
		"#profile-update-interval: 12\n" +
		"#support-url: https://support.example.test/\n" +
		sampleLinks +
		"ss://" + b64("aes-256-gcm:pw") + "@example.test:8388/?plugin=obfs-local#Plugin\n"
	h := http.Header{}
	h.Set("Subscription-Userinfo", "upload=1; download=2; total=10; expire=1700000000")
	h.Set("Profile-Web-Page-Url", "https%3A%2F%2Fexample.test%2F")
	h.Set("Announce", "base64:"+b64("hello"))
	p, err := subs.ParseResponse([]byte(b64(body)), h)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Servers) != 2 {
		t.Fatalf("servers: %+v", p.Servers)
	}
	if p.Skipped != 3 || p.SkippedBy["wireguard"] != 1 || p.SkippedBy["http"] != 1 || p.SkippedBy["shadowsocks-plugin"] != 1 {
		t.Fatalf("skipped: %d %#v", p.Skipped, p.SkippedBy)
	}
	if p.Meta.ProfileTitle != "My Provider" || p.Meta.WebPageURL != "https://example.test/" ||
		p.Meta.Announce != "hello" || p.Meta.UpdateInterval != "12" ||
		!p.Meta.HasUserInfo || p.Meta.UserInfo.Total != 10 {
		t.Fatalf("meta: %+v", p.Meta)
	}
	if _, err := subs.ParseResponse([]byte(`{"outbounds":[]}`), nil); err == nil {
		t.Fatal("JSON body accepted")
	}
}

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

func TestFetchFallbackAndSanitizedErrors(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		if r.URL.Query().Get("token") != "topsecret" {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, "ok-body")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	res, err := subs.Fetch(context.Background(), subs.FetchOptions{
		URL:           "http://127.0.0.1:1/sub?token=topsecret",
		FallbackHosts: []string{u.Host},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.UsedFallbackHost || string(res.Body) != "ok-body" {
		t.Fatalf("fallback result: %+v", res)
	}
	if gotUA != subs.DefaultUserAgent {
		t.Fatalf("user agent: %q", gotUA)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer bad.Close()
	_, err = subs.Fetch(context.Background(), subs.FetchOptions{URL: bad.URL + "/private-path?token=topsecret"})
	if err == nil {
		t.Fatal("HTTP error accepted")
	}
	if strings.Contains(err.Error(), "topsecret") || strings.Contains(err.Error(), "private-path") {
		t.Fatalf("error leaks secret URL: %v", err)
	}
}

func TestFetchMalformedRedirectIsPrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://example.test/secret%zz")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	_, err := subs.Fetch(context.Background(), subs.FetchOptions{URL: srv.URL + "/private"})
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
		t.Fatalf("redirect error: %v", err)
	}
}

func TestFetchRejectsIncompleteListAndHidesReferer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/secret" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		if r.Referer() != "" {
			t.Error("subscription URL sent as Referer")
		}
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprintln(w, "trojan://test@example.test:443#One")
	}))
	defer srv.Close()
	_, err := subs.Fetch(context.Background(), subs.FetchOptions{URL: srv.URL + "/secret?key=private"})
	if err == nil || !strings.Contains(err.Error(), "206") {
		t.Fatalf("incomplete subscription: %v", err)
	}
}
