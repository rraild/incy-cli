package bridge

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBuildModes(t *testing.T) {
	const profile = `{"inbounds":[{"protocol":"tun","tag":"old"},{"protocol":"socks","tag":"mixed","listen":"0.0.0.0","settings":{"auth":"password"}},{"protocol":"socks","port":5}],"outbounds":[{"protocol":"freedom","tag":"direct"}],"routing":{"rules":[{"type":"field","network":"tcp,udp","outboundTag":"direct"}]},"dns":{"servers":["9.9.9.9"]}}`
	for _, tun := range []bool{false, true} {
		cfg, err := BuildConfig(profile, MinimalServer{}, Options{SocksPort: 20808, HTTPPort: 20809, TUN: tun})
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Inbounds []struct {
				Protocol, Listen string
				Port             int
				Settings         struct {
					Name, Auth, AutoOutboundsInterface string
					AutoSystemRoutingTable             []string
				}
			}
			Routing struct {
				Rules []struct{ OutboundTag string }
			}
			DNS struct{ Servers []string }
		}
		if err := json.Unmarshal([]byte(cfg), &c); err != nil {
			t.Fatal(err)
		}
		want := 2
		if tun {
			want++
		}
		if len(c.Inbounds) != want {
			t.Fatal("unexpected listeners")
		}
		for i, p := range []string{"socks", "http"} {
			ib := c.Inbounds[i]
			if ib.Protocol != p || ib.Listen != "127.0.0.1" || ib.Port != 20808+i {
				t.Fatal("bad loopback proxy")
			}
		}
		if c.Inbounds[0].Settings.Auth != "noauth" {
			t.Fatal("app credentials inherited")
		}
		rules := c.Routing.Rules
		if rules[len(rules)-1].OutboundTag != "direct" || c.DNS.Servers[0] != "9.9.9.9" {
			t.Fatal("profile changed")
		}
		if tun {
			ib := c.Inbounds[2]
			if ib.Protocol != "tun" || ib.Settings.Name != TUNName || ib.Settings.AutoOutboundsInterface != "auto" || rules[0].OutboundTag != "incy-cli-dns" {
				t.Fatal("TUN settings")
			}
			if !reflect.DeepEqual(ib.Settings.AutoSystemRoutingTable, []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"}) {
				t.Fatal("incomplete routes")
			}
		}
	}
}

func TestRejectInvalidProfile(t *testing.T) {
	for _, cfg := range []string{"null", "{", "{}"} {
		if _, err := BuildConfig(cfg, MinimalServer{}, Options{TUN: true, SocksPort: 10808, HTTPPort: 10809}); err == nil {
			t.Fatal(cfg)
		}
	}
}
