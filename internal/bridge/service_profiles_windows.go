package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
)

// The privileged service never opens the user's DB, follows user-supplied
// paths or accepts a configuration blob over its control interface.
type approvedProfile struct {
	ID, Name, Config string
}
type approvalSet map[string]approvedProfile

func ProfileKey(id, raw string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id+"\x00"+raw)))
}

func approveProfile(s incydb.Server) (approvedProfile, error) {
	var cfg map[string]any
	if err := json.Unmarshal([]byte(s.FullConfig), &cfg); err != nil || cfg == nil || s.ID == "" {
		return approvedProfile{}, fmt.Errorf("missing stored server configuration")
	}
	for k := range cfg {
		switch k {
		case "inbounds", "outbounds", "dns", "routing", "policy", "stats", "fakedns", "observatory", "burstObservatory":
		default:
			delete(cfg, k)
		}
	}
	if !safeSettings(cfg) {
		return approvedProfile{}, fmt.Errorf("external files or local transports are not supported")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return approvedProfile{}, err
	}
	p := approvedProfile{s.ID, s.Name, string(raw)}
	_, err = p.build(10808, 10809)
	return p, err
}

func safeSettings(v any) bool {
	switch val := v.(type) {
	case map[string]any:
		for key, child := range val {
			k := strings.ToLower(key)
			if strings.Contains(k, "file") || k == "certificates" || k == "masterkeylog" || k == "sockopt" || k == "unix" {
				return false
			}
			if k == "protocol" {
				switch child {
				case "socks", "mixed", "http", "vless", "vmess", "hysteria", "shadowsocks", "trojan", "freedom", "blackhole", "dns", "wireguard", "tun":
				default:
					return false
				}
			}
			if !safeSettings(child) {
				return false
			}
		}
	case []any:
		for _, child := range val {
			if !safeSettings(child) {
				return false
			}
		}
	case string:
		s := strings.ToLower(val)
		if strings.HasPrefix(s, "ext:") || strings.HasPrefix(s, "ext-ip:") || strings.HasPrefix(s, "file:") || strings.HasPrefix(s, "unix:") || strings.HasPrefix(s, "\\\\") {
			return false
		}
	}
	return true
}

func (p approvedProfile) build(sp, hp int) (string, error) {
	return BuildConfig(p.Config, MinimalServer{}, Options{TUN: true, SocksPort: sp, HTTPPort: hp, LogLevel: "none"})
}

func snapshotProfiles() (approvalSet, string, error) {
	local := paths.Detect()
	rp, err := LoadRouting(local)
	if err != nil {
		return nil, "", err
	}
	geo, err := rp.GeoDir(local)
	if err != nil {
		return nil, "", err
	}
	db, err := incydb.Open(local.DBPath())
	if err != nil {
		return nil, "", err
	}
	defer db.Close()
	servers, err := db.Servers()
	if err != nil {
		return nil, "", err
	}
	profiles := make(approvalSet)
	for _, s := range servers {
		key := rp.Key(ProfileKey(s.ID, s.FullConfig))
		s.FullConfig, err = rp.Apply(s.FullConfig)
		if err != nil {
			continue
		}
		p, err := approveProfile(s)
		if err != nil {
			continue
		}
		profiles[key] = p
	}
	if len(profiles) == 0 {
		return nil, "", fmt.Errorf("no compatible profiles in INCY")
	}
	return profiles, geo, nil
}

func readProfiles(dir string) (approvalSet, error) {
	data, err := os.ReadFile(filepath.Join(dir, "profiles.json"))
	if err != nil {
		return nil, err
	}
	var a approvalSet
	if json.Unmarshal(data, &a) != nil || len(a) == 0 {
		return nil, fmt.Errorf("invalid service profiles")
	}
	return a, nil
}
