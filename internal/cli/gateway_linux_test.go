package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"incy-cli/internal/paths"
)

func TestGatewayPicker(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(gatewayDir(), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(gatewayDir(), "server.json")
	old := []byte(`{"server":"a.example.test","port":443,"password":"fake-auth"}`)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	list := sampleCatalog(t)
	data, _ := json.Marshal(list)
	if err := importGateway(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"null", `[{}]`, string(data) + `{}`, strings.Replace(string(data), `"hysteria"`, `"freedom"`, 1)} {
		if importGateway(strings.NewReader(bad)) == nil {
			t.Fatal("accepted broken import")
		}
	}
	m, err := readGatewayMenu()
	if err != nil || len(m.list) != 4 || m.current != 1 || m.cursor != 1 {
		t.Fatal("did not preserve legacy selection", err)
	}
	if i, err := m.find("ГРУППА"); err != nil || i != 0 {
		t.Fatal("exact name match")
	}
	if _, err := m.find("руп"); err == nil {
		t.Fatal("ambiguous substring")
	}
	if i, err := m.find("3"); err != nil || i != 2 {
		t.Fatal("number lookup")
	}
	m.cursor = 3
	frame := m.frame(gatewayHealth{}, 50, 7)
	if m.scroll != 2 || !strings.Contains(frame, "Группа · #2") || strings.Contains(frame, "fake-auth") {
		t.Fatal("scroll or display")
	}
	next, _ := json.Marshal(list[0])
	calls := 0
	err = applyGateway(path, old, next, func(verify bool) bool { calls++; return !verify })
	restored, _ := os.ReadFile(path)
	if err == nil || calls != 2 || !bytes.Equal(restored, old) {
		t.Fatal("failed rollback")
	}
	if err := applyGateway(path, old, next, func(verify bool) bool { return verify }); err != nil {
		t.Fatal(err)
	}
	cfg, err := gatewayConfig(path, "/tmp/test.sock")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cfg, "freedom") || !strings.Contains(cfg, `"leastPing"`) || !strings.Contains(cfg, `"burstObservatory"`) || !strings.Contains(cfg, `"vpn-1"`) {
		t.Fatal("bad group routing")
	}
	info, err := os.Stat(filepath.Join(gatewayDir(), "servers.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("public catalog")
	}
}

func TestGatewayDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range []string{"INCY_DATA_DIR", "INCY_PREFS_DIR", "INCY_CORE_DIR", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, "")
	}
	if defaultGateway() != "" {
		t.Fatal("matched an empty home")
	}
	config := filepath.Join(home, ".config", "incy-gateway", "server.json")
	if err := os.MkdirAll(filepath.Dir(config), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("never read this"), 0600); err != nil {
		t.Fatal(err)
	}
	if defaultGateway() != filepath.Join(home, ".local", "state", "incy-gateway", "socket", "proxy.sock") {
		t.Fatal("missing gateway without Desktop")
	}
	for _, key := range []string{"INCY_DATA_DIR", "INCY_PREFS_DIR", "INCY_CORE_DIR"} {
		t.Setenv(key, home)
		if defaultGateway() != "" {
			t.Fatal("ignored override", key)
		}
		t.Setenv(key, "")
	}
	db := paths.Detect().DBPath()
	if err := os.MkdirAll(filepath.Dir(db), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if defaultGateway() != "" {
		t.Fatal("Desktop database must take precedence")
	}
}

func TestGatewayFrame(t *testing.T) {
	h := gatewayHealth{socket: true}
	m := gatewayMenu{}
	f := m.frame(h, 80, 24)
	if !strings.Contains(f, "SOCKS5: OK") || !strings.Contains(f, gatewayLoopback+": недоступен") {
		t.Fatal("independent status labels")
	}
	if !strings.Contains(m.frame(h, 21, 3), "q выход") {
		t.Fatal("missing quit hint")
	}
}

func TestGatewayConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.json")
	const valid = `{"server":"vpn.example.test","port":443,"password":"private-test-value"}`
	const sock = "/run/test/proxy.sock"
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := gatewayConfig(path, sock)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Inbounds []struct {
			Protocol, Listen string
			Port             int
		}
		Outbounds []struct {
			Protocol       string
			StreamSettings struct {
				Security    string
				TLSSettings struct {
					ServerName    string
					AllowInsecure bool
				}
				HysteriaSettings struct {
					Version int
					Auth    string
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(cfg), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Inbounds) != 1 || len(parsed.Outbounds) != 1 {
		t.Fatal("unexpected listeners or fallback")
	}
	in, out := parsed.Inbounds[0], parsed.Outbounds[0]
	if in.Protocol != "mixed" || in.Listen != sock || in.Port != 0 || out.Protocol != "hysteria" {
		t.Fatal("unexpected gateway transport")
	}
	s := out.StreamSettings
	if s.Security != "tls" || s.TLSSettings.AllowInsecure || s.TLSSettings.ServerName != "vpn.example.test" || s.HysteriaSettings.Version != 2 || s.HysteriaSettings.Auth != "private-test-value" {
		t.Fatal("missing Hysteria2 authentication or certificate validation")
	}
	for _, bad := range []string{valid + valid, strings.Replace(valid, "443", "0", 1), strings.Replace(valid, "private-test-value", "", 1), strings.Replace(valid, "password", "private-test-value", 1), strings.Repeat(" ", 65537) + valid} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := gatewayConfig(path, sock); err == nil || strings.Contains(err.Error(), "private-test-value") {
			t.Fatal("invalid config accepted or echoed")
		}
	}
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := gatewayConfig(path, sock); err == nil {
		t.Fatal("accepted world-readable credentials")
	}
}

func TestGatewaySocketLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ln.SetUnlinkOnClose(false)
	if removeStaleSocket(path) == nil {
		t.Fatal("removed active socket")
	}
	ln.Close()
	if err := removeStaleSocket(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("stale socket remains")
	}
}

func TestRelayHalfClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxy.sock")
	up, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	deadline := time.Now().Add(4 * time.Second)
	client.SetDeadline(deadline)
	ln.SetDeadline(deadline)
	up.SetDeadline(deadline)
	conn, err := ln.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	go forwardGateway(conn, path)
	server, err := up.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetDeadline(deadline)
	if _, err := client.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	client.CloseWrite()
	if b, err := io.ReadAll(server); err != nil || string(b) != "request" {
		t.Fatalf("request: %q %v", b, err)
	}
	if _, err := server.Write([]byte("response")); err != nil {
		t.Fatal(err)
	}
	server.CloseWrite()
	if b, err := io.ReadAll(client); err != nil || string(b) != "response" {
		t.Fatalf("response: %q %v", b, err)
	}
}
