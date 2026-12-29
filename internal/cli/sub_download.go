package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"incy-cli/internal/incydb"
	"incy-cli/internal/subs"
)

func (env subRefreshEnv) downloadSubscriptions(targets []incydb.Subscription) ([]incydb.SubscriptionUpdate, bool, error) {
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
		return nil, false, fmt.Errorf("обновление отменено, база не изменена: %s", strings.Join(failures, "; "))
	}
	return updates, partial, nil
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
