package subs_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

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
