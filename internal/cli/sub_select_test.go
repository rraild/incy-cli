package cli

import (
	"bytes"
	"strings"
	"testing"

	"incy-cli/internal/incydb"
)

func TestSelectSubscriptions(t *testing.T) {
	list := []incydb.Subscription{
		{ID: "aaaaaaaa-1111", Name: "Provider One", IsEnabled: true},
		{ID: "aaaaaaaa-2222", Name: "Provider Two", IsEnabled: false},
		{ID: "bbbbbbbb-3333", Name: "Другая", IsEnabled: true},
	}
	cases := []struct {
		sel   string
		want  []string
		bad   bool
		words string
	}{
		{"all", []string{"Provider One", "Другая"}, false, ""},
		{"", []string{"Provider One", "Другая"}, false, ""},
		{"2", []string{"Provider Two"}, false, ""},
		{"#3", []string{"Другая"}, false, ""},
		{"1", []string{"Provider One"}, false, ""},
		{"provider two", []string{"Provider Two"}, false, ""},
		{"provider", nil, true, "несколько"},
		{"друг", []string{"Другая"}, false, ""},
		{"bbbbbbbb", []string{"Другая"}, false, ""},
		{"aaaaaaaa-1111", []string{"Provider One"}, false, ""},
		{"4", nil, true, "нет подписки"},
		{"missing", nil, true, "не найдена"},
	}
	for _, tc := range cases {
		got, err := selectSubscriptions(list, tc.sel)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), tc.words) {
				t.Fatalf("selector %q: err=%v, want %q", tc.sel, err, tc.words)
			}
			continue
		}
		if err != nil {
			t.Fatalf("selector %q: %v", tc.sel, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("selector %q: got %d", tc.sel, len(got))
		}
		for i := range got {
			if got[i].Name != tc.want[i] {
				t.Fatalf("selector %q: got %q want %q", tc.sel, got[i].Name, tc.want[i])
			}
		}
	}
}

func TestRefreshInvalidSelection(t *testing.T) {
	numeric := []incydb.Subscription{{ID: "12345678-abcd", Name: "Test"}}
	if match, err := selectSubscriptions(numeric, "12345678"); err != nil || len(match) != 1 {
		t.Fatalf("numeric ID: %v", err)
	}
	for _, args := range [][]string{{""}, {"#"}, {"1", "2"}, {"--dryrun"}, {"https://example.test/secret"}} {
		if _, _, err := parseRefreshArgs(args); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("bad selector: %v", err)
		}
	}
	list := []incydb.Subscription{{Name: "Test", ID: "11111111-abc"}, {Name: "test", ID: "22222222-abc"}}
	if _, err := selectSubscriptions(list, "TEST"); err == nil {
		t.Fatal("duplicate name selected")
	}
}

func TestSubscriptionsListRedaction(t *testing.T) {
	var out bytes.Buffer
	const link = "https://example.test/secret?token=private"
	if err := listSubscriptions(&out, []incydb.Subscription{{ID: "abcdef12-3456", Name: link, URL: link}, {Name: "test\x1b[31m", URL: link}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "abcdef12") || strings.Contains(out.String(), "secret") || strings.Contains(out.String(), "\x1b") {
		t.Fatalf("list: %q", out.String())
	}
}
