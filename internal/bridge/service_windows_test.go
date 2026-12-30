package bridge

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"incy-cli/internal/incydb"
)

func TestServiceRequest(t *testing.T) {
	profiles := approvalSet{"approved": {ID: "server"}}
	p, sp, hp, code := serviceRequest([]string{serviceName, "approved", "10808", "10809"}, profiles)
	if code != 0 || p.ID != "server" || sp != 10808 || hp != 10809 {
		t.Fatal("valid selection rejected")
	}
	for _, args := range [][]string{
		nil, {serviceName, "approved", "10808", "10809", "--core"},
		{serviceName, "unknown", "10808", "10809"},
		{serviceName, "approved", "-1", "10809"},
		{serviceName, "approved", "10808", "10808"},
		{serviceName, "approved", "80", "10809"},
		{serviceName, "approved", "10808", "65536"},
	} {
		if _, _, _, code := serviceRequest(args, profiles); code == 0 {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestProfileApproval(t *testing.T) {
	raw := `{"log":{"error":"injected"},"api":{"listen":"injected"},"inbounds":[{"listen":"injected","protocol":"socks"}],"outbounds":[{"protocol":"freedom","tag":"direct"}]}`
	key := ProfileKey("server", raw)
	if key == ProfileKey("other", raw) || key == ProfileKey("server", raw+" ") {
		t.Fatal("profile version not bound")
	}
	p, err := approveProfile(incydb.Server{ID: "server", FullConfig: raw})
	if err != nil {
		t.Fatal(err)
	}
	built, err := p.build(10808, 10809)
	if err != nil || strings.Contains(built, "injected") {
		t.Fatal("unexpected listener or log")
	}
	for _, raw := range []string{
		`{"outbounds":[{"protocol":"unknown"}]}`,
		`{"outbounds":[{"protocol":"vless","settings":{"keyFile":"test"}}]}`,
		`{"outbounds":[{"protocol":"vless","settings":{"masterKeyLog":"test"}}]}`,
		`{"routing":{"rules":[{"ip":["ext:external.dat:example"]}]},"outbounds":[{"protocol":"freedom"}]}`,
	} {
		if _, err := approveProfile(incydb.Server{ID: "server", FullConfig: raw}); err == nil {
			t.Fatal(raw)
		}
	}
}

func TestProfileApprovalPerApp(t *testing.T) {
	rp := RoutingProfile{processes: []string{"C:/Apps/Browser/browser.exe"}}
	raw, err := rp.Apply(probeConfig)
	if err != nil {
		t.Fatal(err)
	}
	p, err := approveProfile(incydb.Server{ID: "server", FullConfig: raw})
	if err != nil {
		t.Fatal(err)
	}
	built, err := p.build(10808, 10809)
	if err != nil || !strings.Contains(built, `"process":["C:/Apps/Browser/browser.exe"]`) {
		t.Fatal("lost process rule in protected profile", err)
	}
}

func TestServicePermissions(t *testing.T) {
	if serviceRights != 0x34 {
		t.Fatal("expected query/start/stop permissions only")
	}
	const sid = "S-1-5-21-1-2-3-1000"
	for _, acl := range []string{serviceACL(sid), directoryACL(sid)} {
		sd, err := windows.SecurityDescriptorFromString(acl)
		if err != nil {
			t.Fatal(err)
		}
		if d, _, err := sd.DACL(); err != nil || d == nil {
			t.Fatal("missing ACL")
		}
	}
}
