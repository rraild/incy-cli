package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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

func downloadSmall(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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

func lockUpdate(exe string) (func(), error) {
	lockPath := exe + ".update.lock"
	// Recover from an abruptly terminated process. Even three consecutive HTTP
	// timeouts are shorter than this lease.
	if st, err := os.Lstat(lockPath); err == nil && st.Mode().IsRegular() && time.Since(st.ModTime()) > 15*time.Minute {
		_ = os.Remove(lockPath)
	}
	f, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil, errors.New("обновление уже выполняется")
		}
		return nil, fmt.Errorf("создать блокировку обновления: %w", err)
	}
	_ = f.Close()
	return func() { _ = os.Remove(lockPath) }, nil
}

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
		return fmt.Errorf("сохранить текущий файл в резервной копии: %w", err)
	}
	if err := os.Rename(replacement, target); err != nil {
		_ = os.Rename(backup, target)
		return fmt.Errorf("заменить исполняемый файл: %w", err)
	}
	return nil
}

// installRelease downloads the platform binary into the target directory, verifies
// its SHA-256 against SHA256SUMS.txt, and swaps it in with a backup.
func installRelease(ctx context.Context, client *http.Client, rel *releaseInfo, exe string) error {
	exeAsset, ok := rel.asset(releaseExeAsset)
	if !ok || exeAsset.URL == "" {
		return fmt.Errorf("в релизе %s нет %s", rel.Tag, releaseExeAsset)
	}
	sumAsset, ok := rel.asset(releaseSumAsset)
	if !ok || sumAsset.URL == "" {
		return fmt.Errorf("в релизе %s нет %s", rel.Tag, releaseSumAsset)
	}
	sums, err := downloadSmall(ctx, client, sumAsset.URL, 1<<20)
	if err != nil {
		return fmt.Errorf("скачать %s: %w", releaseSumAsset, err)
	}
	want := parseChecksums(sums)[releaseExeAsset]
	if want == "" {
		return fmt.Errorf("в %s нет суммы для %s", releaseSumAsset, releaseExeAsset)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, exeAsset.URL, nil)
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
	tmp, err := os.CreateTemp(dir, ".incy-cli-update-*")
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
	if err := ctx.Err(); err != nil {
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
