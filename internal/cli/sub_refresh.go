package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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
		dbPath:           p.DBPath(),
		backupDir:        filepath.Join(p.StateDir, "backups"),
		fetch:            defaultSubFetcher,
		guiRunning:       guiRunning,
		cliConnected:     func() bool { return bridge.ReadStatus() != nil },
		serviceInstalled: bridge.ServiceInstalled,
		now:              time.Now,
		timeout:          time.Minute,
		out:              os.Stdout,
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

// runSubRefresh fetches every selected subscription first, then updates the
// database in one transaction. Nothing is written if any fetch or parse fails.
func runSubRefresh(env subRefreshEnv, selector string) error {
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

	var updates []incydb.SubscriptionUpdate
	var failures []string
	partial := false
	for i := range targets {
		s := &targets[i]
		name := subLabel(s.Name)
		fmt.Fprintf(env.out, "Загружаю «%s»...\n", name)
		ctx, cancel := context.WithTimeout(context.Background(), env.timeout)
		res, err := env.fetch(ctx, s.URL, subs.SplitFallbackHosts(s.FallbackHosts))
		cancel()
		if err != nil {
			failures = append(failures, fmt.Sprintf("«%s»: %v", name, err))
			continue
		}
		parsed, err := subs.ParseResponse(res.Body, res.Headers)
		if err != nil {
			failures = append(failures, fmt.Sprintf("«%s»: %v", name, err))
			continue
		}
		upd, err := buildSubscriptionUpdate(s.ID, parsed)
		if err != nil {
			failures = append(failures, fmt.Sprintf("«%s»: не удалось собрать конфигурацию", name))
			continue
		}
		if parsed.Skipped > 0 {
			partial = true
			fmt.Fprintf(env.out, "  пропущено ссылок: %d (%s)\n", parsed.Skipped, formatSkipReasons(parsed.SkippedBy))
		}
		upd.Source = s
		upd.ReplaceGroups = env.replaceGroups
		updates = append(updates, upd)
	}
	if len(failures) > 0 {
		return fmt.Errorf("обновление отменено, база не изменена: %s", strings.Join(failures, "; "))
	}

	now := env.now()
	preview, err := db.PreviewSubscriptions(updates, now)
	if err != nil {
		return fmt.Errorf("проверка на копии базы: %w", err)
	}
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

func formatSkipReasons(by map[string]int) string {
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, by[k]))
	}
	return strings.Join(parts, ", ")
}

func selectSubscriptions(subsList []incydb.Subscription, selector string) ([]incydb.Subscription, error) {
	if len(subsList) == 0 {
		return nil, fmt.Errorf("подписки не найдены")
	}
	q := strings.TrimSpace(selector)
	if q == "" || strings.EqualFold(q, "all") {
		var out []incydb.Subscription
		for _, s := range subsList {
			if s.IsEnabled {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("нет включённых подписок; укажи номер или имя")
		}
		return out, nil
	}
	number := strings.HasPrefix(q, "#")
	q = strings.TrimPrefix(q, "#")
	if n, err := strconv.Atoi(q); err == nil && (number || len(q) < 8) {
		if n < 1 || n > len(subsList) {
			return nil, fmt.Errorf("нет подписки #%d (доступно 1–%d)", n, len(subsList))
		}
		return []incydb.Subscription{subsList[n-1]}, nil
	}
	if number {
		return nil, fmt.Errorf("после # укажи номер подписки")
	}
	lq := strings.ToLower(q)
	// Exact id first, then a unique long prefix.
	for _, s := range subsList {
		if s.ID == q {
			return []incydb.Subscription{s}, nil
		}
	}
	if len(q) >= 8 {
		var matched []incydb.Subscription
		for _, s := range subsList {
			if strings.HasPrefix(strings.ToLower(s.ID), lq) {
				matched = append(matched, s)
			}
		}
		if len(matched) == 1 {
			return matched, nil
		}
		if len(matched) > 1 {
			return nil, fmt.Errorf("несколько подписок подходят под ID: %s; укажи номер", formatSubCandidates(matched))
		}
	}
	var exact, candidates []incydb.Subscription
	for _, s := range subsList {
		if strings.EqualFold(s.Name, q) {
			exact = append(exact, s)
		} else if strings.Contains(strings.ToLower(s.Name), lq) {
			candidates = append(candidates, s)
		}
	}
	if len(exact) > 0 {
		candidates = exact
	}
	switch len(candidates) {
	case 0:
		return nil, fmt.Errorf("подписка не найдена")
	case 1:
		return candidates, nil
	default:
		return nil, fmt.Errorf("найдено несколько подписок: %s; укажи номер", formatSubCandidates(candidates))
	}
}

func formatSubCandidates(list []incydb.Subscription) string {
	parts := make([]string, 0, len(list))
	for _, s := range list {
		id := s.ID
		if len(id) > 8 {
			id = id[:8]
		}
		parts = append(parts, fmt.Sprintf("«%s» (%s)", subLabel(s.Name), id))
	}
	return strings.Join(parts, ", ")
}

func buildSubscriptionUpdate(subID string, parsed subs.Parsed) (incydb.SubscriptionUpdate, error) {
	upd := incydb.SubscriptionUpdate{
		SubscriptionID: subID,
		SupportURL:     parsed.Meta.SupportURL,
		WebPageURL:     parsed.Meta.WebPageURL,
		AnnounceURL:    parsed.Meta.AnnounceURL,
		Announce:       parsed.Meta.Announce,
	}
	if parsed.Meta.HasUserInfo {
		ui := parsed.Meta.UserInfo
		upd.UserInfo = &incydb.UserInfoUpdate{
			Upload: ui.Upload, Download: ui.Download, Total: ui.Total, Expire: ui.Expire,
		}
	}
	for _, s := range parsed.Servers {
		full, err := subs.BuildFullConfig(s)
		if err != nil {
			return upd, err
		}
		upd.Servers = append(upd.Servers, incydb.ServerInput{
			Name: s.Name, Address: s.Address, Port: s.Port, Protocol: s.Protocol,
			UUID: s.UUID, Password: s.Password, Method: s.Method, Flow: s.Flow,
			Encryption: s.Encryption, AlterID: s.AlterID,
			Network: s.Network, Security: s.Security, SNI: s.SNI,
			Fingerprint: s.Fingerprint, PublicKey: s.PublicKey, ShortID: s.ShortID,
			SpiderX: s.SpiderX, Path: s.Path, Host: s.Host,
			ServiceName: s.ServiceName, Authority: s.Authority, ALPN: s.ALPN,
			HeaderType: s.HeaderType, XHTTPMode: s.XHTTPMode, XHTTPExtra: s.XHTTPExtra,
			Finalmask: s.Finalmask, Hy2Obfs: s.Hy2Obfs, Hy2ObfsPass: s.Hy2ObfsPass,
			Hy2UpMbps: s.Hy2UpMbps, Hy2DownMbps: s.Hy2DownMbps, FullConfig: full,
		})
	}
	return upd, nil
}
