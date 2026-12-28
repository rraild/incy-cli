package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"incy-cli/internal/bridge"
)

const (
	updateRepo       = "rraild/incy-cli"
	defaultUpdateAPI = "https://api.github.com"
	releaseExeAsset  = "incy-cli.exe"
	releaseSumAsset  = "SHA256SUMS.txt"
)

var updateClient = &http.Client{Timeout: 2 * time.Minute}

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type releaseInfo struct {
	Tag         string         `json:"tag_name"`
	Name        string         `json:"name"`
	URL         string         `json:"html_url"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	PublishedAt string         `json:"published_at"`
	Assets      []releaseAsset `json:"assets"`
}

func (r *releaseInfo) asset(name string) (releaseAsset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return releaseAsset{}, false
}

// fetchLatestRelease asks GitHub for the latest published release. Drafts and
// prereleases are not returned by this endpoint.
func fetchLatestRelease(client *http.Client, apiBase, repo string) (*releaseInfo, error) {
	if client == nil {
		client = updateClient
	}
	endpoint := strings.TrimRight(apiBase, "/") + "/repos/" + repo + "/releases/latest"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "incy-cli/"+Version)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub Releases: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("GitHub Releases: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &apiErr)
		msg := strings.TrimSpace(apiErr.Message)
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("GitHub Releases: %s", clip(msg, 160))
	}
	var rel releaseInfo
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("GitHub Releases: %w", err)
	}
	rel.Tag = strings.TrimSpace(rel.Tag)
	if rel.Tag == "" {
		return nil, errors.New("GitHub Releases: empty release tag")
	}
	return &rel, nil
}

type semver struct{ major, minor, patch int }

func parseSemver(s string) (semver, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	nums := make([]int, 3)
	for i, part := range parts {
		if part == "" {
			return semver{}, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return semver{}, false
		}
		nums[i] = n
	}
	return semver{nums[0], nums[1], nums[2]}, true
}

func compareSemver(a, b semver) int {
	for _, d := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// newerVersion reports whether latest is newer than current. A "dev" or
// unparseable local build is treated as older than any tagged release.
func newerVersion(latest, current string) bool {
	lv, ok := parseSemver(latest)
	if !ok {
		return false
	}
	if current == "" || current == "dev" {
		return true
	}
	cv, ok := parseSemver(current)
	if !ok {
		return true
	}
	return compareSemver(lv, cv) > 0
}

// parseChecksums reads sha256sum-style lines ("HEX  filename" or
// "HEX *filename") from SHA256SUMS.txt.
func parseChecksums(data []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		out[filepath.Base(name)] = hash
	}
	return out
}

func downloadSmall(client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "incy-cli/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("response too large")
	}
	return data, nil
}

func backupPath(exe string) string { return exe + ".old" }

// swapExecutable replaces target with replacement and keeps the previous
// binary as target.old. Renaming the running EXE is allowed on Windows and
// Unix; the running process keeps its old image until it restarts.
func swapExecutable(target, replacement string) error {
	backup := backupPath(target)
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("удалить старую копию: %w", err)
	}
	if err := os.Rename(target, backup); err != nil {
		if os.IsNotExist(err) {
			return os.Rename(replacement, target)
		}
		return fmt.Errorf("переместить текущий EXE в резервную копию: %w", err)
	}
	if err := os.Rename(replacement, target); err != nil {
		_ = os.Rename(backup, target)
		return fmt.Errorf("заменить EXE: %w", err)
	}
	return nil
}

// installRelease downloads incy-cli.exe into the target directory, verifies
// its SHA-256 against SHA256SUMS.txt, and swaps it in with a backup.
func installRelease(client *http.Client, rel *releaseInfo, exe string) error {
	exeAsset, ok := rel.asset(releaseExeAsset)
	if !ok || exeAsset.URL == "" {
		return fmt.Errorf("в релизе %s нет %s", rel.Tag, releaseExeAsset)
	}
	sumAsset, ok := rel.asset(releaseSumAsset)
	if !ok || sumAsset.URL == "" {
		return fmt.Errorf("в релизе %s нет %s", rel.Tag, releaseSumAsset)
	}
	sums, err := downloadSmall(client, sumAsset.URL, 1<<20)
	if err != nil {
		return fmt.Errorf("скачать %s: %w", releaseSumAsset, err)
	}
	want := parseChecksums(sums)[releaseExeAsset]
	if want == "" {
		return fmt.Errorf("в %s нет суммы для %s", releaseSumAsset, releaseExeAsset)
	}
	req, err := http.NewRequest(http.MethodGet, exeAsset.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "incy-cli/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("скачать %s: %w", releaseExeAsset, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("скачать %s: HTTP %s", releaseExeAsset, resp.Status)
	}
	dir := filepath.Dir(exe)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".incy-cli-update-*.exe")
	if err != nil {
		return fmt.Errorf("создать временный файл: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), resp.Body)
	if err != nil {
		return fmt.Errorf("скачать %s: %w", releaseExeAsset, err)
	}
	if exeAsset.Size > 0 && n != exeAsset.Size {
		return fmt.Errorf("размер %s не совпал: получено %d, ожидалось %d", releaseExeAsset, n, exeAsset.Size)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("SHA-256 не совпал для %s: получено %s, ожидалось %s", releaseExeAsset, got, want)
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	mode := os.FileMode(0o755)
	if info, err := os.Stat(exe); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if err := swapExecutable(exe, tmpName); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// rollbackUpdate swaps the executable with its .old backup. Running it again
// swaps back, so a failed rollback can be undone without re-downloading.
func rollbackUpdate(exe string, out io.Writer) (bool, error) {
	backup := backupPath(exe)
	if _, err := os.Stat(backup); err != nil {
		if os.IsNotExist(err) {
			return false, errors.New("нет резервной копии для отката: сначала выполни incy-cli update --install")
		}
		return false, err
	}
	swap := exe + ".rollback"
	_ = os.Remove(swap)
	if err := os.Rename(exe, swap); err != nil {
		return false, fmt.Errorf("откат: %w", err)
	}
	if err := os.Rename(backup, exe); err != nil {
		_ = os.Rename(swap, exe)
		return false, fmt.Errorf("откат: %w", err)
	}
	if err := os.Rename(swap, backup); err != nil {
		_ = os.Remove(swap)
	}
	fmt.Fprintf(out, "Выполнен откат: восстановлен %s\nПредыдущий файл сохранён как %s\nПовторный --rollback вернёт его обратно.\n", exe, backup)
	return true, nil
}

type updateMode int

const (
	updateCheck updateMode = iota
	updateInstall
	updateRollback
)

// runUpdate performs one update action. It is separated from cmdUpdate so
// tests can use a fake release server and a temporary executable path.
func runUpdate(mode updateMode, current, exe, apiBase string, client *http.Client, out io.Writer) (bool, error) {
	if out == nil {
		out = io.Discard
	}
	if client == nil {
		client = updateClient
	}
	if mode == updateRollback {
		return rollbackUpdate(exe, out)
	}
	rel, err := fetchLatestRelease(client, apiBase, updateRepo)
	if err != nil {
		return false, err
	}
	latest := rel.Tag
	lv, ok := parseSemver(latest)
	if !ok {
		return false, fmt.Errorf("GitHub Releases: неожиданный тег %s", clip(latest, 40))
	}
	fmt.Fprintf(out, "Текущая версия: %s\nПоследний релиз: %s", current, latest)
	if rel.PublishedAt != "" {
		if t, err := time.Parse(time.RFC3339, rel.PublishedAt); err == nil {
			fmt.Fprintf(out, " (%s)", t.Local().Format("02.01.2006"))
		}
	}
	fmt.Fprintln(out)
	newer := newerVersion(latest, current)
	if mode == updateCheck {
		switch {
		case newer && current == "dev":
			fmt.Fprintf(out, "Доступен релиз %s (текущая сборка dev).\n", latest)
			if rel.URL != "" {
				fmt.Fprintf(out, "Релиз: %s\n", rel.URL)
			}
			fmt.Fprintln(out, "Установить: incy-cli update --install")
		case newer:
			fmt.Fprintf(out, "Доступно обновление %s.\n", latest)
			if rel.URL != "" {
				fmt.Fprintf(out, "Релиз: %s\n", rel.URL)
			}
			fmt.Fprintln(out, "Установить: incy-cli update --install")
		case current == "dev":
			fmt.Fprintln(out, "Установлена dev-сборка.")
		default:
			cv, ok := parseSemver(current)
			if !ok {
				fmt.Fprintf(out, "Не удалось сравнить версии (%s и %s).\n", current, latest)
				break
			}
			if compareSemver(lv, cv) == 0 {
				fmt.Fprintln(out, "Установлена последняя версия.")
			} else {
				fmt.Fprintf(out, "Текущая версия %s новее последнего релиза %s.\n", current, latest)
			}
		}
		return false, nil
	}
	if mode != updateInstall {
		return false, fmt.Errorf("неизвестное действие обновления")
	}
	if cv, ok := parseSemver(current); ok {
		switch compareSemver(lv, cv) {
		case 0:
			fmt.Fprintln(out, "Уже установлена последняя версия.")
			return false, nil
		case -1:
			fmt.Fprintf(out, "Установленная версия %s новее последнего релиза %s; обновление не требуется.\n", current, latest)
			return false, nil
		}
	}
	fmt.Fprintf(out, "Скачиваю %s…\n", releaseExeAsset)
	if err := installRelease(client, rel, exe); err != nil {
		return false, err
	}
	fmt.Fprintf(out, "Обновлено: %s → %s\nФайл: %s\nРезервная копия: %s (откат: incy-cli update --rollback)\nПерезапусти incy-cli, чтобы использовать новую версию.\n", current, latest, exe, backupPath(exe))
	return true, nil
}

func cmdUpdate(args []string) (int, error) {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	install := fs.Bool("install", false, "download, verify SHA-256 and replace this executable")
	rollback := fs.Bool("rollback", false, "restore the previous executable from the .old backup")
	check := fs.Bool("check", false, "only check for a newer release (default)")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: incy-cli update [--check|--install|--rollback]")
	}
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2, fmt.Errorf("update: unexpected arguments")
	}
	modes := 0
	if *check {
		modes++
	}
	if *install {
		modes++
	}
	if *rollback {
		modes++
	}
	if modes > 1 {
		fs.Usage()
		return 2, fmt.Errorf("update: choose one of --check, --install, --rollback")
	}
	mode := updateCheck
	if *install {
		mode = updateInstall
	} else if *rollback {
		mode = updateRollback
	}
	exe := ""
	if mode != updateCheck {
		p, err := os.Executable()
		if err != nil {
			return 1, err
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		exe = p
		if bridge.ReadStatus() != nil {
			fmt.Println("Активное подключение CLI продолжит работать на прежней версии до переподключения.")
		}
	}
	changed, err := runUpdate(mode, Version, exe, defaultUpdateAPI, updateClient, os.Stdout)
	if err != nil {
		return 1, err
	}
	if changed && bridge.ServiceInstalled() {
		fmt.Println("Служба IncyCliTunnel использует отдельную копию EXE в Program Files.")
		fmt.Println("Чтобы обновить и её: incy-cli service remove, затем incy-cli service install (нужен UAC).")
	}
	return 0, nil
}
