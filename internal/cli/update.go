package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"incy-cli/internal/bridge"
)

const (
	updateRepo       = "rraild/incy-cli"
	defaultUpdateAPI = "https://api.github.com"
	releaseSumAsset  = "SHA256SUMS.txt"
)

var updateClient = &http.Client{Timeout: 2 * time.Minute}

var releaseExeAsset = executableAsset(runtime.GOOS, runtime.GOARCH)

func executableAsset(platform, arch string) string {
	if platform == "windows" && arch == "amd64" {
		return "incy-cli.exe"
	}
	return "incy-cli-" + platform + "-" + arch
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
	ctx := context.Background()
	if out == nil {
		out = io.Discard
	}
	if client == nil {
		client = updateClient
	}
	if mode != updateCheck && exe != "" {
		unlock, err := lockUpdate(exe)
		if err != nil {
			return false, err
		}
		defer unlock()
	}
	if mode == updateRollback {
		return rollbackUpdate(exe, out)
	}
	rel, err := fetchLatestRelease(ctx, client, apiBase, updateRepo)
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
	if newer {
		if asset, ok := rel.asset(releaseExeAsset); !ok || asset.URL == "" {
			return false, fmt.Errorf("в релизе %s нет %s для этой платформы", latest, releaseExeAsset)
		}
	}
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
	if err := installRelease(ctx, client, rel, exe); err != nil {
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
