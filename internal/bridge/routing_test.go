package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"incy-cli/internal/paths"
)

func routingFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestRouting(t *testing.T) {
	p := paths.Paths{PrefsDir: t.TempDir()}
	routingFile(t, p.PrefsPath(), `{"routingProfilesEnabled":true,"selectedProfileId":"active"}`)
	routingFile(t, filepath.Join(p.PrefsDir, "routing", "active.json"), `{
 "id":"active","Name":"test","GlobalProxy":true,"bypassPrivateIPs":true,
 "RouteOrder":"block-proxy-direct","DomainStrategy":"IPIfNonMatch",
 "DirectSites":["regexp:(?i)\\.test\\.?$"],"BlockSites":["domain:ads.test"],"ProxySites":["domain:media.test"],
 "DomesticDNSType":"DoH","DomesticDNSDomain":"https://192.0.2.1/dns-query",
 "RemoteDNSType":"DoH","RemoteDNSDomain":"https://192.0.2.2/dns-query",
 "DnsHosts":{"a.test":"192.0.2.3"},"sourceURL":"must-not-copy"}`)
	rp, err := LoadRouting(p)
	if err != nil {
		t.Fatal(err)
	}
	key := rp.Key("server")
	rp.Name = "renamed"
	if rp.Key("server") != key {
		t.Fatal("renaming invalidated approval")
	}
	for _, balanced := range []bool{false, true} {
		raw := probeConfig
		field, tag := "outboundTag", "proxy"
		if balanced {
			field, tag = "balancerTag", "pool"
			raw = strings.Replace(raw, "proxy", "node", 1)
			raw = raw[:len(raw)-1] + `,"routing":{"balancers":[{"tag":"pool"}],"rules":[{"network":"tcp,udp","balancerTag":"pool"}]}}`
		}
		cfg, err := rp.Apply(raw)
		if err != nil {
			t.Fatal(err)
		}
		built, err := BuildConfig(cfg, MinimalServer{}, Options{TUN: true, SocksPort: 10808, HTTPPort: 10809})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(built, "must-not-copy") {
			t.Fatal("subscription metadata included")
		}
		var got struct {
			Routing struct {
				Rules          []map[string]any
				DomainStrategy string
				Balancers      []any
			}
			DNS struct {
				Servers []struct {
					Tag, Address string
					SkipFallback bool
					Domains      []string
				}
				Hosts map[string]string
			}
		}
		if err = json.Unmarshal([]byte(built), &got); err != nil {
			t.Fatal(err)
		}
		rules := got.Routing.Rules
		if len(rules) != 8 || rules[0]["outboundTag"] != "incy-cli-dns" || rules[1]["outboundTag"] != "direct" || rules[2][field] != tag || rules[3]["outboundTag"] != "block" || rules[4][field] != tag || rules[5]["outboundTag"] != "direct" || rules[6]["ip"].([]any)[0] != "geoip:private" || rules[7][field] != tag {
			t.Fatalf("incorrect routing %v", rules)
		}
		if got.Routing.DomainStrategy != "IPIfNonMatch" || balanced && len(got.Routing.Balancers) != 1 {
			t.Fatal("lost strategy or balancer")
		}
		servers := got.DNS.Servers
		if len(servers) != 2 || servers[0].Address != rp.DomesticDNSDomain || servers[1].Address != rp.RemoteDNSDomain || !servers[0].SkipFallback || servers[0].Domains[0] != rp.DirectSites[0] || got.DNS.Hosts["a.test"] != "192.0.2.3" {
			t.Fatal(got.DNS)
		}
	}
	rp.DirectSites = nil
	if rp.Key("server") == key {
		t.Fatal("stale policy accepted")
	}
	*rp.GlobalProxy = false
	cfg, err := rp.Apply(probeConfig)
	if err != nil || !strings.Contains(cfg, `"network":"tcp,udp","outboundTag":"direct"`) {
		t.Fatal("wrong fallback")
	}
}

func TestRoutingPerApp(t *testing.T) {
	p := paths.Paths{PrefsDir: t.TempDir()}
	routingFile(t, filepath.Join(p.PrefsDir, "routing", "custom.json"), `{"id":"custom","globalProxy":true,"directSites":["domain:example.test"],"remoteDNSIP":"192.0.2.1","domesticDNSIP":"192.0.2.2","processes":["injected.exe"]}`)
	const raw = `{"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"dns_out","protocol":"dns"},{"tag":"block","protocol":"blackhole"},{"tag":"node","protocol":"vless"}],"routing":{"balancers":[{"tag":"pool"}],"rules":[{"outboundTag":"dns_out","port":"53"},{"network":"tcp,udp","balancerTag":"pool"}]}}`
	for _, id := range []string{"", "default", "bypass_lan", "bypass_cn", "custom"} {
		load := func(enabled bool, apps string) *RoutingProfile {
			t.Helper()
			routingFile(t, p.PrefsPath(), fmt.Sprintf(`{"routingProfilesEnabled":%t,"selectedProfileId":%q,"perAppProxyEnabled":%t,"perAppProxyMode":"bypass","perAppProxyApps":%s}`, id != "", id, enabled, apps))
			rp, err := LoadRouting(p)
			if err != nil {
				t.Fatal(err)
			}
			return rp
		}
		base := load(false, `["test.exe"]`)
		if base.ProcessCount() != 0 || id != "custom" && base.Key("server") != "server" {
			t.Fatal("disabled bypass modified policy")
		}
		rp := load(true, `["test.exe","b.exe"]`)
		key := rp.Key("server")
		if rp.HasProfile() != (id == "custom") || rp.ProcessCount() != 2 || key == base.Key("server") || key == load(true, `["test.exe"]`).Key("server") || key != load(true, `["b.exe","test.exe"]`).Key("server") {
			t.Fatal("incorrect approval key", id)
		}
		cfg, err := rp.Apply(raw)
		if err != nil {
			t.Fatal(err)
		}
		built, err := BuildConfig(cfg, MinimalServer{}, Options{TUN: true, SocksPort: 10808, HTTPPort: 10809})
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Routing struct {
				Rules []struct {
					Process                  []string
					OutboundTag, BalancerTag string
				}
				Balancers []any
			}
		}
		if err := json.Unmarshal([]byte(built), &got); err != nil {
			t.Fatal(err)
		}
		rules := got.Routing.Rules
		idx := 2 // TUN DNS, original DNS, process, fallback
		if id == "custom" {
			idx = 3
		} // two profile DNS rules
		if len(rules) <= idx+1 || rules[0].OutboundTag != "incy-cli-dns" || rules[idx].OutboundTag != "direct" || strings.Join(rules[idx].Process, ",") != "b.exe,test.exe" || rules[len(rules)-1].BalancerTag != "pool" || len(got.Routing.Balancers) != 1 || strings.Contains(built, "injected.exe") {
			t.Fatalf("%s: bad process priority: %+v", id, rules)
		}
		if _, err := rp.Apply(`{"outbounds":[]}`); err == nil {
			t.Fatal("missing direct outbound")
		}
	}
}

func TestRoutingFiles(t *testing.T) {
	p := paths.Paths{PrefsDir: t.TempDir(), DataDir: t.TempDir()}
	rp, err := LoadRouting(p)
	if err != nil || rp != nil || rp.Key("server") != "server" {
		t.Fatal("missing preferences changed behavior")
	}
	for _, id := range []string{"../other", "missing"} {
		routingFile(t, p.PrefsPath(), fmt.Sprintf(`{"routingProfilesEnabled":true,"selectedProfileId":%q}`, id))
		if _, err := LoadRouting(p); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
	dir := filepath.Join(p.DataDir, "geo_profiles", "a")
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("ok")))
	rp = &RoutingProfile{GeoIPHash: hash, GeositeHash: hash}
	for _, name := range []string{"geoip.dat", "geosite.dat"} {
		routingFile(t, filepath.Join(dir, name), "ok")
		routingFile(t, filepath.Join(p.DataDir, "geo_profiles", "b", name), "stale")
	}
	if got, err := rp.GeoDir(p); err != nil || got != dir {
		t.Fatal(got, err)
	}
	routingFile(t, filepath.Join(dir, "geosite.dat"), "wrong")
	if _, err := rp.GeoDir(p); err == nil {
		t.Fatal("accepted inconsistent geo pair")
	}
}

func TestListRoutingProfiles(t *testing.T) {
	p := paths.Paths{PrefsDir: t.TempDir()}
	dir := filepath.Join(p.PrefsDir, "routing")
	routingFile(t, filepath.Join(dir, "zeta.json"), `{"id":"zeta","name":"Zeta","globalProxy":true}`)
	routingFile(t, filepath.Join(dir, "alpha.json"), `{"id":"alpha","name":"  Alpha  ","globalProxy":false}`)
	routingFile(t, filepath.Join(dir, "noname.json"), `{"id":"noname","globalProxy":true}`)
	routingFile(t, filepath.Join(dir, "broken.json"), `{"id":"broken"}`)
	routingFile(t, filepath.Join(dir, "badjson.json"), `{`)
	routingFile(t, filepath.Join(dir, "fake.json"), `{"id":"fake","name":"Fake","globalProxy":true,"fakeDNS":true}`)
	routingFile(t, filepath.Join(dir, "bypass_lan.json"), `{"id":"bypass_lan","name":"Builtin","globalProxy":true}`)
	routingFile(t, filepath.Join(dir, "notes.txt"), `ignored`)
	got := ListRoutingProfiles(p)
	want := []RoutingProfileInfo{
		{ID: "alpha", Name: "Alpha"},
		{ID: "noname", Name: "noname"},
		{ID: "zeta", Name: "Zeta"},
	}
	if len(got) != len(want) {
		t.Fatalf("profiles: %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("profile %d: got %#v want %#v", i, got[i], want[i])
		}
	}
	if rp, err := LoadRoutingProfile(p, "zeta"); err != nil || rp.Name != "Zeta" {
		t.Fatalf("load zeta: %#v, %v", rp, err)
	}
	for _, id := range []string{"", "default", "bypass_lan", "bypass_cn", "../x", "missing"} {
		if _, err := LoadRoutingProfile(p, id); err == nil {
			t.Fatalf("accepted id %q", id)
		}
	}
	if !IsBuiltinRoutingProfile("bypass_lan") || !IsBuiltinRoutingProfile("default") || IsBuiltinRoutingProfile("alpha") {
		t.Fatal("builtin detection")
	}
}
