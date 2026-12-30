package cli

import (
	"fmt"
	"strings"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
)

func cmdRoute(args []string) (int, error) {
	if len(args) > 1 {
		return 2, fmt.Errorf("usage: incy-cli route [domain|IPv4]")
	}
	p := paths.Detect()
	rp, err := bridge.LoadRouting(p)
	if err != nil {
		return 1, err
	}
	if n := rp.ProcessCount(); n > 0 {
		fmt.Printf("Per App Proxy · напрямую: %d правил процессов\n", n)
	}
	if !rp.HasProfile() {
		fmt.Println("Используются правила из конфигурации сервера.")
		if len(args) > 0 {
			return 1, fmt.Errorf("select a downloaded routing profile in INCY first")
		}
	} else {
		fmt.Println("Профиль INCY ·", strings.TrimSpace(fit(rp.Name, 100)))
		fmt.Printf("Порядок %s · direct %d + %d IP · proxy %d + %d IP · block %d + %d IP\n", rp.RouteOrder, len(rp.DirectSites), len(rp.DirectIP), len(rp.ProxySites), len(rp.ProxyIP), len(rp.BlockSites), len(rp.BlockIP))
	}
	if bridge.ServiceInstalled() {
		s, _, db, e := resolveServer("")
		if db != nil {
			db.Close()
		}
		if e == nil {
			if e = bridge.CheckProfile(rp.Key(bridge.ProfileKey(s.ID, s.FullConfig))); e != nil {
				fmt.Println("Служба ·", e)
			} else {
				fmt.Println("Служба · профиль выбранного сервера актуален")
			}
		}
	}
	if len(args) == 1 {
		tag, err := rp.ProbeRoute(p, args[0])
		if err != nil {
			return 1, err
		}
		fmt.Printf("%s → %s (локальная проверка правил без DNS)\n", args[0], tag)
	}
	return 0, nil
}
