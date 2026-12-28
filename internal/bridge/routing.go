package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"incy-cli/internal/paths"
)

// Only read the normalized profile saved by Desktop. Subscription URLs,
// provider metadata and credentials do not belong in the routing policy.
type RoutingProfile struct {
	ID, Name                                                       string
	GlobalProxy                                                    *bool
	BypassPrivateIPs, FakeDNS                                      bool
	DirectSites, ProxySites, BlockSites                            []string
	DirectIP, ProxyIP, BlockIP                                     []string
	RouteOrder, DomainStrategy                                     string
	GeoIPHash, GeositeHash                                         string
	RemoteDNSType, RemoteDNSDomain, RemoteDNSIP, RemoteDNS         string
	DomesticDNSType, DomesticDNSDomain, DomesticDNSIP, DomesticDNS string
	DNSHosts                                                       map[string]any
}

func LoadRouting(p paths.Paths) (*RoutingProfile, error) {
	var prefs struct {
		RoutingProfilesEnabled bool
		SelectedProfileID      string
	}
	data, err := os.ReadFile(p.PrefsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &prefs); err != nil {
		return nil, fmt.Errorf("read routing preferences: %w", err)
	}
	id := prefs.SelectedProfileID
	if !prefs.RoutingProfilesEnabled || id == "" {
		return nil, nil
	}
	// Built-ins have no downloaded file. Keep their embedded server policy.
	if IsBuiltinRoutingProfile(id) {
		return nil, nil
	}
	return LoadRoutingProfile(p, id)
}

// IsBuiltinRoutingProfile reports whether id is one of the app's embedded
// profiles, which leave the server's own policy in place.
func IsBuiltinRoutingProfile(id string) bool {
	switch id {
	case "default", "bypass_lan", "bypass_cn":
		return true
	}
	return false
}

func validRoutingID(id string) bool {
	return id != "" && filepath.IsLocal(id) && !strings.ContainsAny(id, "/\\:") && id != "."
}

// LoadRoutingProfile reads and validates one downloaded profile by its ID.
func LoadRoutingProfile(p paths.Paths, id string) (*RoutingProfile, error) {
	if !validRoutingID(id) || IsBuiltinRoutingProfile(id) {
		return nil, fmt.Errorf("invalid routing profile ID")
	}
	data, err := os.ReadFile(filepath.Join(p.PrefsDir, "routing", id+".json"))
	if err != nil {
		return nil, fmt.Errorf("open selected routing profile in INCY and refresh it: %w", err)
	}
	var rp RoutingProfile
	if json.Unmarshal(data, &rp) != nil || rp.ID != id || rp.GlobalProxy == nil {
		return nil, fmt.Errorf("invalid selected routing profile in INCY")
	}
	if rp.FakeDNS {
		return nil, fmt.Errorf("selected profile requires unsupported FakeDNS")
	}
	if rp.RouteOrder == "" {
		rp.RouteOrder = "block-proxy-direct"
	}
	order := strings.Split(rp.RouteOrder, "-")
	if len(order) != 3 || !slices.Contains(order, "direct") || !slices.Contains(order, "proxy") || !slices.Contains(order, "block") {
		return nil, fmt.Errorf("invalid routing order")
	}
	if rp.DomainStrategy == "" {
		rp.DomainStrategy = "AsIs"
	}
	if rp.BypassPrivateIPs && !slices.Contains(rp.DirectIP, "geoip:private") {
		rp.DirectIP = append(rp.DirectIP, "geoip:private")
	}
	return &rp, nil
}

// RoutingProfileInfo describes one downloaded routing profile for pickers.
type RoutingProfileInfo struct {
	ID, Name string
}

// ListRoutingProfiles returns the compatible profiles saved by Desktop in
// PrefsDir/routing, sorted by display name. Unreadable or unsupported files
// are skipped so a picker never offers a profile the CLI would reject.
func ListRoutingProfiles(p paths.Paths) []RoutingProfileInfo {
	entries, err := os.ReadDir(filepath.Join(p.PrefsDir, "routing"))
	if err != nil {
		return nil
	}
	var out []RoutingProfileInfo
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		rp, err := LoadRoutingProfile(p, id)
		if err != nil {
			continue
		}
		name := strings.TrimSpace(rp.Name)
		if name == "" {
			name = id
		}
		out = append(out, RoutingProfileInfo{ID: id, Name: name})
	}
	sort.Slice(out, func(i, j int) bool {
		li, lj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Bind service approvals to both server and policy. Cosmetic edits and
// subscription refresh timestamps should not require another approval.
func (r *RoutingProfile) Key(serverKey string) string {
	if r == nil {
		return serverKey
	}
	policy := *r
	policy.Name, policy.ID = "", ""
	b, _ := json.Marshal(policy)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(serverKey+"\x00routing-v1\x00"), b...)))
}

func (r *RoutingProfile) GeoDir(p paths.Paths) (string, error) {
	if r == nil || r.GeoIPHash == "" && r.GeositeHash == "" {
		return p.GeoDir(), nil
	}
	root := filepath.Join(p.DataDir, "geo_profiles")
	entries, _ := os.ReadDir(root)
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(root, entry.Name()))
		}
	}
	for _, dir := range append(dirs, filepath.Join(p.DataDir, "geo"), p.CoreDir) {
		if dir != "" && matchesGeo(filepath.Join(dir, "geoip.dat"), r.GeoIPHash) && matchesGeo(filepath.Join(dir, "geosite.dat"), r.GeositeHash) {
			return dir, nil
		}
	}
	return "", fmt.Errorf("matching geoip.dat and geosite.dat missing, refresh the routing profile in INCY")
}

func matchesGeo(path, want string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 256<<20 {
		return false
	}
	if want == "" {
		return true
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && strings.EqualFold(fmt.Sprintf("%x", h.Sum(nil)), want)
}

type destination struct{ field, tag string }

func (d destination) rule(match string, value any) map[string]any {
	return map[string]any{"type": "field", match: value, d.field: d.tag}
}

// Retain the server's load balancer instead of assuming every server
// has a single outbound tagged "proxy".
func destinations(cfg, routing map[string]any) (map[string]destination, error) {
	dst := map[string]destination{}
	outs, _ := cfg["outbounds"].([]any)
	for _, v := range outs {
		ob, _ := v.(map[string]any)
		tag, _ := ob["tag"].(string)
		if tag == "" {
			continue
		}
		d := destination{"outboundTag", tag}
		switch ob["protocol"] {
		case "freedom":
			dst["direct"] = d
		case "blackhole":
			dst["block"] = d
		case "dns":
		default:
			if tag == "proxy" {
				dst["proxy"] = d
			}
		}
	}
	rules, _ := routing["rules"].([]any)
	for _, v := range rules {
		rule, _ := v.(map[string]any)
		if tag, _ := rule["balancerTag"].(string); tag != "" && rule["network"] == "tcp,udp" {
			dst["proxy"] = destination{"balancerTag", tag}
		}
	}
	if len(dst) != 3 {
		return nil, fmt.Errorf("routing requires direct, block and proxy or balancer destinations")
	}
	return dst, nil
}

func (r *RoutingProfile) Apply(raw string) (string, error) {
	if r == nil {
		return raw, nil
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(raw), &cfg) != nil || cfg == nil {
		return "", fmt.Errorf("routing requires a stored server configuration")
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	dst, err := destinations(cfg, routing)
	if err != nil {
		return "", err
	}
	rules, err := r.configureDNS(cfg, dst)
	if err != nil {
		return "", err
	}
	groups := map[string]struct{ sites, ips []string }{
		"block": {r.BlockSites, r.BlockIP}, "proxy": {r.ProxySites, r.ProxyIP}, "direct": {r.DirectSites, r.DirectIP},
	}
	for _, name := range strings.Split(r.RouteOrder, "-") {
		g := groups[name]
		if len(g.sites) > 0 {
			rules = append(rules, dst[name].rule("domain", g.sites))
		}
		if len(g.ips) > 0 {
			rules = append(rules, dst[name].rule("ip", g.ips))
		}
	}
	fallback := "proxy"
	if !*r.GlobalProxy {
		fallback = "direct"
	}
	routing["rules"] = append(rules, dst[fallback].rule("network", "tcp,udp"))
	routing["domainStrategy"] = r.DomainStrategy
	b, err := json.Marshal(cfg)
	return string(b), err
}

func dnsAddress(kind, domain, ip, legacy string) (string, error) {
	if ip == "" {
		ip = legacy
	}
	switch strings.ToLower(kind) {
	case "doh":
		if strings.HasPrefix(domain, "https://") {
			return domain, nil
		}
	case "tcp":
		if ip != "" {
			return "tcp://" + ip, nil
		}
	case "dou", "udp", "":
		if ip != "" {
			return ip, nil
		}
		if kind == "" && domain == "" {
			return "", nil
		}
	}
	return "", fmt.Errorf("unsupported or incomplete DNS settings in routing profile")
}

func (r *RoutingProfile) configureDNS(cfg map[string]any, dst map[string]destination) ([]any, error) {
	remote, err := dnsAddress(r.RemoteDNSType, r.RemoteDNSDomain, r.RemoteDNSIP, r.RemoteDNS)
	if err != nil {
		return nil, err
	}
	domestic, err := dnsAddress(r.DomesticDNSType, r.DomesticDNSDomain, r.DomesticDNSIP, r.DomesticDNS)
	if err != nil {
		return nil, err
	}
	dns, _ := cfg["dns"].(map[string]any)
	if dns == nil {
		dns = map[string]any{}
	}
	if r.DNSHosts != nil {
		dns["hosts"] = r.DNSHosts
		cfg["dns"] = dns
	}
	if remote == "" && domestic == "" {
		return nil, nil
	}
	if remote == "" || domestic == "" {
		return nil, fmt.Errorf("missing remote or domestic DNS server")
	}
	primary, secondary := remote, domestic
	first, second := "proxy", "direct"
	sites := r.DirectSites
	if !*r.GlobalProxy {
		primary, secondary = domestic, remote
		first, second = "direct", "proxy"
		sites = r.ProxySites
	}
	var servers, rules []any
	if len(sites) > 0 {
		servers = append(servers, map[string]any{"address": secondary, "domains": sites, "skipFallback": true, "tag": "incy-dns-" + second})
		rules = append(rules, dst[second].rule("inboundTag", []string{"incy-dns-" + second}))
	}
	servers = append(servers, map[string]any{"address": primary, "tag": "incy-dns-" + first})
	rules = append(rules, dst[first].rule("inboundTag", []string{"incy-dns-" + first}))
	dns["servers"] = servers
	cfg["dns"] = dns
	return rules, nil
}
