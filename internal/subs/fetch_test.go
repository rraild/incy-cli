package subs_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"incy-cli/internal/subs"
)

func TestFetchFallbackAndSanitizedErrors(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		if r.URL.Query().Get("token") != "topsecret" {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, "ok-body")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	res, err := subs.Fetch(context.Background(), subs.FetchOptions{
		URL:           "http://127.0.0.1:1/sub?token=topsecret",
		FallbackHosts: []string{u.Host},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.UsedFallbackHost || string(res.Body) != "ok-body" {
		t.Fatalf("fallback result: %+v", res)
	}
	if gotUA != subs.DefaultUserAgent {
		t.Fatalf("user agent: %q", gotUA)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer bad.Close()
	_, err = subs.Fetch(context.Background(), subs.FetchOptions{URL: bad.URL + "/private-path?token=topsecret"})
	if err == nil {
		t.Fatal("HTTP error accepted")
	}
	if strings.Contains(err.Error(), "topsecret") || strings.Contains(err.Error(), "private-path") {
		t.Fatalf("error leaks secret URL: %v", err)
	}
}

func TestFetchMalformedRedirectIsPrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://example.test/secret%zz")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	_, err := subs.Fetch(context.Background(), subs.FetchOptions{URL: srv.URL + "/private"})
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
		t.Fatalf("redirect error: %v", err)
	}
}

func TestFetchRejectsIncompleteListAndHidesReferer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/secret" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		if r.Referer() != "" {
			t.Error("subscription URL sent as Referer")
		}
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprintln(w, "trojan://test@example.test:443#One")
	}))
	defer srv.Close()
	_, err := subs.Fetch(context.Background(), subs.FetchOptions{URL: srv.URL + "/secret?key=private"})
	if err == nil || !strings.Contains(err.Error(), "206") {
		t.Fatalf("incomplete subscription: %v", err)
	}
}
