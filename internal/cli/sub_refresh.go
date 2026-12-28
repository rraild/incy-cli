package cli

import (
	"context"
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

const subRefreshUsage = "usage: incy-cli sub refresh [all|<n>|<id-prefix>|<name>]"

type subRefreshEnv struct {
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
	if len(args) > 1 {
		return 2, fmt.Errorf(subRefreshUsage)
	}
	selector := "all"
	if len(args) == 1 {
		if args[0] == "-h" || args[0] == "--help" {
			fmt.Println(subRefreshUsage)
			return 0, nil
		}
		if strings.HasPrefix(args[0], "-") {
			return 2, fmt.Errorf(subRefreshUsage)
		}
		selector = args[0]
	}
	if err := runSubRefresh(defaultSubRefreshEnv(), selector); err != nil {
		return 1, err
	}
	return 0, nil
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
	allSubs, err := db.Subscriptions()
	db.Close()
	if err != nil {
		return err
	}
	targets, err := selectSubscriptions(allSubs, selector)
	if err != nil {
		return err
	}

	type pending struct {
		sub     incydb.Subscription
		update  incydb.SubscriptionUpdate
		skipped int
		reasons map[string]int
	}
	var batch []pending
	var updates []incydb.SubscriptionUpdate
	var failures []string
	for _, s := range targets {
		fmt.Fprintf(env.out, "Обновляю «%s»...\n", s.Name)
		ctx, cancel := context.WithTimeout(context.Background(), env.timeout)
		res, err := env.fetch(ctx, s.URL, subs.SplitFallbackHosts(s.FallbackHosts))
		cancel()
		if err != nil {
			failures = append(failures, fmt.Sprintf("«%s»: %v", s.Name, err))
			continue
		}
		parsed, err := subs.ParseResponse(res.Body, res.Headers)
		if err != nil {
			failures = append(failures, fmt.Sprintf("«%s»: %v", s.Name, err))
			continue
		}
		upd, err := buildSubscriptionUpdate(s.ID, parsed)
		if err != nil {
			failures = append(failures, fmt.Sprintf("«%s»: %v", s.Name, err))
			continue
		}
		batch = append(batch, pending{sub: s, update: upd, skipped: parsed.Skipped, reasons: parsed.SkippedBy})
		updates = append(updates, upd)
	}
	if len(failures) > 0 {
		return fmt.Errorf("обновление отменено, база не изменена: %s", strings.Join(failures, "; "))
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

	now := env.now()
	backup := uniqueBackupPath(env.backupDir, now)
	if err := wdb.Backup(backup); err != nil {
		return err
	}
	results, err := wdb.RefreshSubscriptions(updates, now)
	if err != nil {
		return fmt.Errorf("запись в базу: %w", err)
	}

	fmt.Fprintf(env.out, "Резервная копия базы: %s\n", backup)
	totalGroups := 0
	for i, res := range results {
		p := batch[i]
		fmt.Fprintf(env.out, "«%s»: серверов %d (новых %d, обновлено %d, удалено %d)\n",
			p.sub.Name, res.ServersCount, res.Added, res.Updated, res.Removed)
		if p.skipped > 0 {
			fmt.Fprintf(env.out, "  пропущено неподдерживаемых ссылок: %d (%s)\n",
				p.skipped, formatSkipReasons(p.reasons))
		}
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
		return fmt.Errorf("INCY Desktop запущен; закрой его перед обновлением подписки")
	}
	return nil
}

func uniqueBackupPath(dir string, now time.Time) string {
	base := filepath.Join(dir, "incy-"+now.Format("20060102-150405")+".db")
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; ; i++ {
		p := filepath.Join(dir, fmt.Sprintf("incy-%s-%d.db", now.Format("20060102-150405"), i))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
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
	q = strings.TrimPrefix(q, "#")
	if n, err := strconv.Atoi(q); err == nil {
		if n < 1 || n > len(subsList) {
			return nil, fmt.Errorf("нет подписки #%d (доступно 1–%d)", n, len(subsList))
		}
		return []incydb.Subscription{subsList[n-1]}, nil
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
			return nil, fmt.Errorf("несколько подписок подходят под id %q: %s", q, formatSubCandidates(matched))
		}
	}
	for _, s := range subsList {
		if strings.EqualFold(s.Name, q) {
			return []incydb.Subscription{s}, nil
		}
	}
	var candidates []incydb.Subscription
	for _, s := range subsList {
		if strings.Contains(strings.ToLower(s.Name), lq) {
			candidates = append(candidates, s)
		}
	}
	switch len(candidates) {
	case 0:
		return nil, fmt.Errorf("подписка %q не найдена", q)
	case 1:
		return candidates, nil
	default:
		return nil, fmt.Errorf("несколько подписок подходят под %q: %s", q, formatSubCandidates(candidates))
	}
}

func formatSubCandidates(list []incydb.Subscription) string {
	parts := make([]string, 0, len(list))
	for _, s := range list {
		id := s.ID
		if len(id) > 8 {
			id = id[:8]
		}
		parts = append(parts, fmt.Sprintf("«%s» (%s)", s.Name, id))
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
