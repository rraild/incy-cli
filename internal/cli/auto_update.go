package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const automaticUpdateInterval = 24 * time.Hour

var stableTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// Called only once the interactive terminal has opened. On quit, cancel network
// I/O and wait for temporary file cleanup or an already started file swap.
func startAutoUpdate() func() {
	if !isTTY() || os.Getenv("INCY_CLI_AUTO_UPDATE") == "0" || !stableTag.MatchString(strings.TrimSuffix(Version, "+local")) {
		return func() {}
	}
	exe, err := os.Executable()
	if err != nil || strings.EqualFold(filepath.Base(exe), "incy-cli-service.exe") {
		return func() {}
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return func() {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	done := make(chan string, 1)
	go func() {
		stamp := filepath.Join(cache, "incy-cli", "update-check")
		tag, err := autoUpdate(ctx, Version, exe, stamp, defaultUpdateAPI, updateClient)
		if err != nil {
			tag = ""
		}
		done <- tag
	}()
	return func() {
		cancel()
		if tag := <-done; tag != "" {
			fmt.Printf("Обновление %s установлено. Новая версия откроется при следующем запуске.\n", tag)
		}
	}
}

func autoUpdate(ctx context.Context, current, exe, stamp, apiBase string, client *http.Client) (string, error) {
	unlock, err := lockUpdate(exe)
	if err != nil {
		return "", err
	}
	defer unlock()
	if info, err := os.Stat(stamp); err == nil {
		if age := time.Since(info.ModTime()); age >= 0 && age < automaticUpdateInterval {
			return "", nil
		}
	}
	rel, err := fetchLatestRelease(ctx, client, apiBase, updateRepo)
	if err != nil {
		return "", err
	}
	if !stableTag.MatchString(rel.Tag) {
		return "", fmt.Errorf("unexpected release tag %q", rel.Tag)
	}
	var installed string
	if newerVersion(rel.Tag, current) {
		if err := installRelease(ctx, client, rel, exe); err != nil {
			return "", err
		}
		installed = rel.Tag
	}
	// A failed or interrupted download must remain eligible on the next launch.
	if os.MkdirAll(filepath.Dir(stamp), 0o700) == nil {
		_ = os.WriteFile(stamp, []byte(rel.Tag), 0o600)
	}
	return installed, nil
}
