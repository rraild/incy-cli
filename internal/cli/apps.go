package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

// Use executable paths only. Command lines and process environments can
// contain credentials and are never needed for a process routing rule.
func runningApps() ([]string, error) {
	paths, err := processPaths()
	if err != nil {
		return nil, err
	}
	var apps []string
	seen := map[string]bool{}
	for _, path := range paths {
		s, err := prefs.NormalizeApp(path)
		if err != nil || !filepath.IsAbs(s) || seen[prefs.AppKey(s)] {
			continue
		}
		seen[prefs.AppKey(s)] = true
		apps = append(apps, s)
	}
	slices.SortFunc(apps, func(a, b string) int {
		if c := strings.Compare(strings.ToLower(filepath.Base(a)), strings.ToLower(filepath.Base(b))); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return apps, nil
}

const appsUsage = "usage: incy-cli apps [list|on|off|bypass|running|installed|add [--name|--path] <app>...|remove <app>...]"

func (l language) appError(err error) error {
	if l == "en" {
		return err
	}
	switch {
	case errors.Is(err, prefs.ErrAppsChanged):
		return errors.New("Per App Proxy изменился в Desktop, открой список заново")
	case errors.Is(err, prefs.ErrAppInvalid):
		return errors.New("Укажи имя процесса или абсолютный путь без масок")
	case errors.Is(err, prefs.ErrAppPath):
		return errors.New("Нужен полный путь к программе или папке")
	case errors.Is(err, prefs.ErrAppMatch):
		return errors.New("Для папки нужен путь, для имени — имя процесса")
	case errors.Is(err, prefs.ErrAppMode):
		return errors.New("Per App Proxy: выбери apps bypass или отключи через apps off")
	case errors.Is(err, prefs.ErrUnknownMatch):
		return errors.New("Per App Proxy: неизвестный способ сравнения")
	case errors.Is(err, prefs.ErrInvalidMatch):
		return errors.New("Per App Proxy: проверь режим сопоставления имени и пути")
	}
	return err
}

func cmdApps(args []string) (int, error) {
	lang := loadLanguage(tuiStorePath())
	if len(args) == 1 && args[0] == "installed" {
		for _, path := range installedApps(lang).paths() {
			fmt.Println(path)
		}
		return 0, nil
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(appsUsage)
		return 0, nil
	}
	if len(args) == 1 && args[0] == "running" {
		apps, err := runningApps()
		if err != nil {
			return 1, err
		}
		for _, app := range apps {
			fmt.Println(app)
		}
		return 0, nil
	}
	if mobileDefault() || defaultGateway() != "" {
		return 1, errors.New(lang.tr("Для Per App Proxy нужен INCY Desktop на этом компьютере", "Per App Proxy requires INCY Desktop on this computer"))
	}
	return lang.editApps(paths.Detect().PrefsPath(), args, bridge.ServiceInstalled())
}

func (l language) editApps(path string, args []string, service bool) (int, error) {
	a, err := prefs.LoadPerApp(path)
	if err != nil {
		return 1, err
	}
	if len(args) == 0 || len(args) == 1 && args[0] == "list" {
		fmt.Println(l.appSummary(a))
		for _, app := range a.Apps {
			mode := a.Match[app]
			if mode == "" {
				mode = "auto"
			}
			fmt.Printf("  %-5s %s\n", plainText(mode), plainText(app))
		}
		return 0, nil
	}
	before := a.Clone()
	action, rest := args[0], args[1:]
	switch action {
	case "on", "off", "bypass":
		if len(rest) > 0 {
			return 2, fmt.Errorf(appsUsage)
		}
		if action == "bypass" {
			a.Mode = "bypass"
		}
		a.Enabled = action != "off"
	case "add", "remove":
		mode := ""
		if action == "add" && len(rest) > 0 && (rest[0] == "--name" || rest[0] == "--path") {
			mode, rest = rest[0][2:], rest[1:]
		}
		if len(rest) == 0 {
			return 2, fmt.Errorf(appsUsage)
		}
		for _, app := range rest {
			if strings.HasPrefix(app, "--") {
				return 2, fmt.Errorf(appsUsage)
			}
			if action == "add" {
				if err := a.Add(app, mode); err != nil {
					return 2, l.appError(err)
				}
			} else {
				i := a.Index(app)
				if i < 0 {
					return 1, fmt.Errorf("%s", l.tr("процесс не найден, укажи точное значение из apps", "process not found; use the exact entry from apps"))
				}
				a.Remove(i)
			}
		}
	default:
		return 2, fmt.Errorf(appsUsage)
	}
	if err := prefs.SavePerApp(path, before, a); err != nil {
		return 1, l.appError(err)
	}
	fmt.Println(l.appSummary(a))
	fmt.Println(l.appsSaved(service))
	return 0, nil
}

func (l language) appSummary(a prefs.PerApp) string {
	mode := l.tr("без VPN", "bypass VPN")
	if a.Mode != "" && a.Mode != "bypass" {
		mode = l.tr("режим Desktop: ", "Desktop mode: ") + plainText(a.Mode)
	}
	state := l.tr("выкл", "off")
	if a.Enabled {
		state = l.tr("вкл", "on")
	}
	return fmt.Sprintf("Per App Proxy · %s · %s: %d", state, mode, len(a.Apps))
}

func (l language) appsSaved(service bool) string {
	if service {
		return l.tr("Сохранено · отключи CLI → i + Enter (service refresh) → подключись", "Saved · disconnect → i + Enter (service refresh) → reconnect")
	}
	return l.tr("Сохранено в INCY Desktop · вступит в силу при следующем подключении", "Saved to INCY Desktop · reconnect to apply changes")
}
