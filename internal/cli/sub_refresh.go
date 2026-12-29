package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
	"incy-cli/internal/subs"
)

const subRefreshUsage = `usage: incy-cli sub refresh [all|<n>|<id-prefix>|<name>] [--dry-run] [--replace-groups] [--allow-partial]
  --dry-run         скачать подписку и показать изменения на временной копии базы
  --replace-groups  разрешить замену групп Desktop отдельными серверами
  --allow-partial   разрешить обновление с пропуском неподдерживаемых или повреждённых ссылок`

type refreshOptions struct {
	dryRun, replaceGroups, allowPartial bool
}

type subRefreshEnv struct {
	refreshOptions
	dbPath           string
	backupDir        string
	fetch            func(ctx context.Context, rawURL string, fallbackHosts []string) (*subs.FetchResult, error)
	guiRunning       func() bool
	cliConnected     func() bool
	serviceInstalled func() bool
	now              func() time.Time
	timeout          time.Duration
	out              io.Writer
}

func defaultSubRefreshEnv() subRefreshEnv {
	p := paths.Detect()
	return subRefreshEnv{
		dbPath:    p.DBPath(),
		backupDir: filepath.Join(p.StateDir, "backups"),
		out:       os.Stdout,
	}
}

func defaultSubFetcher(ctx context.Context, rawURL string, fallbackHosts []string) (*subs.FetchResult, error) {
	return subs.Fetch(ctx, subs.FetchOptions{URL: rawURL, FallbackHosts: fallbackHosts})
}

func cmdSubRefresh(args []string) (int, error) {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println(subRefreshUsage)
		return 0, nil
	}
	selector, opts, err := parseRefreshArgs(args)
	if err != nil {
		return 2, err
	}
	env := defaultSubRefreshEnv()
	env.refreshOptions = opts
	if err := runSubRefresh(env, selector); err != nil {
		return 1, err
	}
	return 0, nil
}

func parseRefreshArgs(args []string) (string, refreshOptions, error) {
	var opts refreshOptions
	var selector string
	for _, arg := range args {
		switch arg {
		case "--dry-run":
			opts.dryRun = true
		case "--replace-groups":
			opts.replaceGroups = true
		case "--allow-partial":
			opts.allowPartial = true
		default:
			arg = strings.TrimSpace(arg)
			if selector != "" || arg == "" || arg == "#" || strings.HasPrefix(arg, "-") || strings.Contains(arg, "://") {
				return "", opts, errors.New(subRefreshUsage)
			}
			selector = arg
		}
	}
	if selector == "" {
		selector = "all"
	}
	return selector, opts, nil
}

func (env *subRefreshEnv) defaults() {
	if env.out == nil {
		env.out = io.Discard
	}
	if env.now == nil {
		env.now = time.Now
	}
	if env.timeout <= 0 {
		env.timeout = time.Minute
	}
	if env.fetch == nil {
		env.fetch = defaultSubFetcher
	}
	if env.guiRunning == nil {
		env.guiRunning = guiRunning
	}
	if env.cliConnected == nil {
		env.cliConnected = func() bool { return bridge.ReadStatus() != nil }
	}
	if env.serviceInstalled == nil {
		env.serviceInstalled = bridge.ServiceInstalled
	}
}

// runSubRefresh fetches every selected subscription first, then updates the
// database in one transaction. Nothing is written if any fetch or parse fails.
func runSubRefresh(env subRefreshEnv, selector string) error {
	env.defaults()
	if err := refreshPrecondition(env); err != nil {
		return err
	}

	db, err := incydb.Open(env.dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	allSubs, err := db.Subscriptions()
	if err != nil {
		return err
	}
	targets, err := selectSubscriptions(allSubs, selector)
	if err != nil {
		return err
	}

	updates, partial, err := env.downloadSubscriptions(targets)
	if err != nil {
		return err
	}
	now := env.now()
	preview, err := db.PreviewSubscriptions(updates, now)
	if err != nil {
		return fmt.Errorf("проверка на копии базы: %w", err)
	}
	required := env.requiredFlags(preview, partial)
	if env.dryRun || len(required) > 0 {
		fmt.Fprintln(env.out, "Предпросмотр: база не изменена. При записи:")
		for i, r := range preview {
			fmt.Fprintf(env.out, "«%s»: добавить %d, обновить %d, удалить %d (из них групп Desktop: %d)\n",
				subLabel(targets[i].Name), r.Added, r.Updated, r.Removed, r.GroupsRemoved)
		}
		if len(required) > 0 {
			fmt.Fprintf(env.out, "Для записи с этими изменениями нужны флаги: %s\n", strings.Join(required, " "))
		}
		if env.dryRun {
			return nil
		}
		return fmt.Errorf("обновление отменено: требуется подтверждение (%s)", strings.Join(required, " "))
	}

	return env.writeSubscriptions(targets, updates, now)
}

func (env subRefreshEnv) requiredFlags(preview []incydb.RefreshResult, partial bool) []string {
	groups := 0
	for _, r := range preview {
		groups += r.GroupsRemoved
	}
	var required []string
	if groups > 0 && !env.replaceGroups {
		required = append(required, "--replace-groups")
	}
	if partial && !env.allowPartial {
		required = append(required, "--allow-partial")
	}
	return required
}

func (env subRefreshEnv) writeSubscriptions(targets []incydb.Subscription, updates []incydb.SubscriptionUpdate, now time.Time) error {
	// The desktop app may have been started while the network request was in
	// flight; re-check immediately before opening the live database.
	if err := refreshPrecondition(env); err != nil {
		return err
	}

	wdb, err := incydb.OpenForWrite(env.dbPath)
	if err != nil {
		return err
	}
	defer wdb.Close()

	backup, err := createBackup(wdb, env.backupDir, now)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.out, "Резервная копия базы: %s\n", filepath.Base(backup))
	if err := refreshPrecondition(env); err != nil {
		return err
	}
	results, err := wdb.RefreshSubscriptions(updates, now)
	if err != nil {
		return fmt.Errorf("запись в базу: %w", err)
	}

	totalGroups := 0
	for i, res := range results {
		fmt.Fprintf(env.out, "«%s»: серверов %d (новых %d, обновлено %d, удалено %d)\n",
			subLabel(targets[i].Name), res.ServersCount, res.Added, res.Updated, res.Removed)
		totalGroups += res.GroupsRemoved
	}
	if totalGroups > 0 {
		fmt.Fprintf(env.out, "Внимание: строки-группы/балансировщики (%d) заменены отдельными серверами.\n", totalGroups)
		fmt.Fprintln(env.out, "Обновление подписки в INCY Desktop вернёт группы; профили службы тоже нужно обновить.")
	}
	if env.serviceInstalled() {
		fmt.Fprintln(env.out, "Профили службы IncyCliTunnel используют снимок: выполни incy-cli service refresh.")
	}
	return nil
}

func refreshPrecondition(env subRefreshEnv) error {
	if env.cliConnected() {
		return fmt.Errorf("incy-cli подключён; сначала отключи его: incy-cli off")
	}
	if env.guiRunning() {
		return fmt.Errorf("INCY Desktop запущен или не удалось проверить процессы; закрой приложение перед обновлением подписки")
	}
	return nil
}

func createBackup(db *incydb.WDB, dir string, now time.Time) (string, error) {
	base := filepath.Join(dir, "incy-"+now.Format("20060102-150405"))
	for i := 0; i < 100; i++ {
		path := base + ".db"
		if i > 0 {
			path = fmt.Sprintf("%s-%d.db", base, i)
		}
		if err := db.Backup(path); !errors.Is(err, os.ErrExist) {
			return path, err
		}
	}
	return "", fmt.Errorf("не удалось выбрать свободное имя резервной копии")
}
