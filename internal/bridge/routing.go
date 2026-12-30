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
	"incy-cli/internal/prefs"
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
	processes                                                      []string // Desktop preferences only, never read from a downloaded profile
}

func (r *RoutingProfile) HasProfile() bool { return r != nil && r.GlobalProxy != nil }
func (r *RoutingProfile) ProcessCount() int {
	if r == nil {
		return 0
	}
	return len(r.processes)
}

func LoadRouting(p paths.Paths) (*RoutingProfile, error) {
	var settings struct {
		prefs.PerApp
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
	if err = json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("read routing preferences: %w", err)
	}
	processes, err := settings.Processes()
	if err != nil {
		return nil, err
	}
	id := settings.SelectedProfileID
	var rp *RoutingProfile
	if settings.RoutingProfilesEnabled && id != "" && !IsBuiltinRoutingProfile(id) {
		rp, err = LoadRoutingProfile(p, id)
		if err != nil {
			return nil, err
		}
	}
	if len(processes) > 0 {
		if rp == nil {
			rp = &RoutingProfile{}
		}
		rp.processes = processes
	}
	return rp, nil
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
	// Keep existing approvals valid when there are no process exceptions.
	if len(r.processes) > 0 {
		apps, _ := json.Marshal(r.processes)
		serverKey = fmt.Sprintf("%x", sha256.Sum256(append([]byte(serverKey+"\x00process-bypass-v1\x00"), apps...)))
		if !r.HasProfile() {
			return serverKey
		}
	}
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
