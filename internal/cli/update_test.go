package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestUpdateVersionHelpers(t *testing.T) {
	for _, s := range []string{"v1.2.3", "1.2.3", "V2.0.1", "v0.10.0-beta1"} {
		if _, ok := parseSemver(s); !ok {
			t.Fatalf("parse %q failed", s)
		}
	}
	for _, s := range []string{"dev", "", "v1.2", "v1.x.3", "v-1.0.0", "1.2.3.4"} {
		if _, ok := parseSemver(s); ok {
			t.Fatalf("parse %q should fail", s)
		}
	}
	a, _ := parseSemver("v0.10.0")
	b, _ := parseSemver("v0.9.9")
	if compareSemver(a, b) <= 0 || compareSemver(b, a) >= 0 || compareSemver(a, a) != 0 {
		t.Fatal("semver ordering")
	}
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.10.0", "v0.9.9", true},
		{"v1.0.0", "dev", true},
		{"v1.0.0", "custom", true},
		{"bad", "v0.1.0", false},
		{"v1.0.0", "", true},
	}
	for _, c := range cases {
		if got := newerVersion(c.latest, c.current); got != c.want {
			t.Fatalf("newerVersion(%q,%q)=%v want %v", c.latest, c.current, got, c.want)
		}
	}
	sums := parseChecksums([]byte("ABCD" + strings.Repeat("0", 60) + "  incy-cli.exe\n" +
		strings.Repeat("a", 64) + " *other.bin\n\nnot a checksum\n" + strings.Repeat("z", 64) + "  bad.exe\n"))
	want := map[string]string{
		"incy-cli.exe": "abcd" + strings.Repeat("0", 60),
		"other.bin":    strings.Repeat("a", 64),
	}
	if !reflect.DeepEqual(sums, want) {
		t.Fatalf("checksums: %#v", sums)
	}
}

func TestExecutableAsset(t *testing.T) {
	for _, tc := range []struct{ platform, arch, want string }{
		{"windows", "amd64", "incy-cli.exe"},
		{"linux", "amd64", "incy-cli-linux-amd64"},
		{"linux", "arm64", "incy-cli-linux-arm64"},
		{"darwin", "arm64", "incy-cli-darwin-arm64"},
	} {
		if got := executableAsset(tc.platform, tc.arch); got != tc.want {
			t.Errorf("asset = %s, want %s", got, tc.want)
		}
	}
}

func TestUpdateMissingPlatform(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"tag_name":"v1.0.0","assets":[{"name":"other-platform","browser_download_url":"https://example.org/other"}]}`)
	}))
	defer api.Close()
	for _, mode := range []updateMode{updateCheck, updateInstall} {
		var out bytes.Buffer
		changed, err := runUpdate(mode, "dev", "", api.URL, api.Client(), &out)
		if changed || err == nil || !strings.Contains(err.Error(), releaseExeAsset) || strings.Contains(out.String(), "--install") {
			t.Fatalf("unexpected platform fallback: %v, %v, %s", changed, err, out.String())
		}
	}
}

func releaseServer(t *testing.T, bin []byte, sums string, includeSums bool) *httptest.Server {
	t.Helper()
	if sums == "" {
		h := sha256.Sum256(bin)
		sums = fmt.Sprintf("%x  %s\n", h, releaseExeAsset)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/rraild/incy-cli/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		assets := []map[string]any{{
			"name":                 releaseExeAsset,
			"browser_download_url": srv.URL + "/download/" + releaseExeAsset,
			"size":                 len(bin),
		}}
		if includeSums {
			assets = append(assets, map[string]any{
				"name":                 "SHA256SUMS.txt",
				"browser_download_url": srv.URL + "/download/SHA256SUMS.txt",
				"size":                 len(sums),
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v0.2.0",
			"name":         "incy-cli v0.2.0",
			"html_url":     "https://example.test/releases/v0.2.0",
			"published_at": "2026-12-01T10:00:00Z",
			"assets":       assets,
		})
	})
	mux.HandleFunc("/download/"+releaseExeAsset, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bin)
	})
	mux.HandleFunc("/download/SHA256SUMS.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, sums)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdateCheck(t *testing.T) {
	srv := releaseServer(t, []byte("new-binary"), "", true)
	cases := []struct {
		current string
		want    []string
	}{
		{"v0.1.0", []string{"Текущая версия: v0.1.0", "Последний релиз: v0.2.0", "Доступно обновление v0.2.0", "https://example.test/releases/v0.2.0", "incy-cli update --install"}},
		{"v0.2.0", []string{"Установлена последняя версия."}},
		{"v0.3.0", []string{"новее последнего релиза"}},
		{"dev", []string{"Доступен релиз v0.2.0", "текущая сборка dev", "incy-cli update --install"}},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		changed, err := runUpdate(updateCheck, c.current, "", srv.URL, srv.Client(), &buf)
		if err != nil || changed {
			t.Fatalf("check %s: changed=%v err=%v", c.current, changed, err)
		}
		for _, want := range c.want {
			if !strings.Contains(buf.String(), want) {
				t.Fatalf("check %s output missing %q:\n%s", c.current, want, buf.String())
			}
		}
	}
}

func TestUpdateInstallAndRollback(t *testing.T) {
	newBin := []byte("MZ-fictional-new-binary")
	oldBin := []byte("old-binary")
	srv := releaseServer(t, newBin, "", true)
	dir := t.TempDir()
	target := filepath.Join(dir, "incy-cli.exe")
	if err := os.WriteFile(target, oldBin, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	changed, err := runUpdate(updateInstall, "v0.1.0", target, srv.URL, srv.Client(), &buf)
	if err != nil || !changed {
		t.Fatalf("install: changed=%v err=%v out=%s", changed, err, buf.String())
	}
	for _, want := range []string{"Обновлено: v0.1.0 → v0.2.0", "Резервная копия", "--rollback"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("install output missing %q:\n%s", want, buf.String())
		}
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, newBin) {
		t.Fatalf("target not replaced: %q", got)
	}
	if got, _ := os.ReadFile(target + ".old"); !bytes.Equal(got, oldBin) {
		t.Fatalf("backup wrong: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("leftover files: %v", entries)
	}
	// Already latest: no changes, no extra download side effects.
	buf.Reset()
	changed, err = runUpdate(updateInstall, "v0.2.0", target, srv.URL, srv.Client(), &buf)
	if err != nil || changed || !strings.Contains(buf.String(), "Уже установлена последняя версия") {
		t.Fatalf("reinstall: changed=%v err=%v out=%s", changed, err, buf.String())
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, newBin) {
		t.Fatal("target changed on no-op")
	}
	// Rollback restores old binary and keeps the newer one as .old; a second
	// rollback swaps back.
	buf.Reset()
	changed, err = runUpdate(updateRollback, "v0.2.0", target, srv.URL, srv.Client(), &buf)
	if err != nil || !changed || !strings.Contains(buf.String(), "Выполнен откат") {
		t.Fatalf("rollback: changed=%v err=%v out=%s", changed, err, buf.String())
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, oldBin) {
		t.Fatalf("rollback target: %q", got)
	}
	if got, _ := os.ReadFile(target + ".old"); !bytes.Equal(got, newBin) {
		t.Fatalf("rollback backup: %q", got)
	}
	if changed, err = runUpdate(updateRollback, "v0.2.0", target, srv.URL, srv.Client(), io.Discard); err != nil || !changed {
		t.Fatalf("second rollback: %v %v", changed, err)
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, newBin) {
		t.Fatalf("second rollback target: %q", got)
	}
}

func TestUpdateRejectsBrokenRelease(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "incy-cli.exe")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	checkClean := func() {
		t.Helper()
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 || entries[0].Name() != "incy-cli.exe" {
			t.Fatalf("release failure left files: %v", entries)
		}
		if got, _ := os.ReadFile(target); string(got) != "old" {
			t.Fatalf("target modified: %q", got)
		}
	}
	// Wrong SHA-256.
	bad := releaseServer(t, []byte("evil-binary"), strings.Repeat("0", 64)+"  "+releaseExeAsset+"\n", true)
	if _, err := runUpdate(updateInstall, "v0.1.0", target, bad.URL, bad.Client(), io.Discard); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("checksum mismatch accepted: %v", err)
	}
	checkClean()
	// Missing checksum asset.
	noSums := releaseServer(t, []byte("bin"), "", false)
	if _, err := runUpdate(updateInstall, "v0.1.0", target, noSums.URL, noSums.Client(), io.Discard); err == nil || !strings.Contains(err.Error(), "SHA256SUMS.txt") {
		t.Fatalf("missing sums accepted: %v", err)
	}
	checkClean()
	// No backup yet.
	if _, err := runUpdate(updateRollback, "v0.1.0", target, "", nil, io.Discard); err == nil || !strings.Contains(err.Error(), "резервной копии") {
		t.Fatalf("rollback without backup accepted: %v", err)
	}
	// GitHub API errors surface the message on one line.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"API rate limit exceeded\nfor test"}`)
	}))
	defer api.Close()
	if _, err := runUpdate(updateCheck, "v0.1.0", "", api.URL, api.Client(), io.Discard); err == nil || !strings.Contains(err.Error(), "API rate limit exceeded") || strings.Contains(err.Error(), "\n") {
		t.Fatalf("api error: %v", err)
	}
}
