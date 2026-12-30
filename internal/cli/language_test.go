package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

func TestShortcutLayouts(t *testing.T) {
	for i, ru := range []rune("йзкш.амыефдуиьщ") {
		en := rune("qpri/fvstalebmo"[i])
		for _, key := range []rune{ru, unicode.ToUpper(ru), en, unicode.ToUpper(en)} {
			if shortcutRune(key) != en || normalKey(key) != normalKey(en) {
				t.Fatalf("%c should act like %c", key, en)
			}
		}
	}
	for _, key := range "qQйЙ" {
		m := testTUI()
		ev := tuiEvent{key: keyText, r: key}
		if !m.handleKey(ev) {
			t.Fatal("main quit")
		}
		m.confirmInstall = true
		if !m.handleKey(ev) {
			t.Fatal("confirmation quit")
		}
		m.confirmInstall, m.pickRouting = false, true
		if !m.handleKey(ev) {
			t.Fatal("routing quit")
		}
		m.pickRouting = false
		m.apps = &appPicker{}
		if !m.handleKey(ev) {
			t.Fatal("picker quit")
		}
	}
	const text = "ЙqДl.Ф/"
	m := testTUI()
	typeText(m, "."+text)
	if m.query != text || !m.search {
		t.Fatal("search intercepted shortcuts")
	}
	typeText(m, "\x1b")
	m.apps = &appPicker{}
	typeText(m, "/"+text)
	if m.apps.query != text {
		t.Fatal("app search intercepted shortcuts")
	}
	typeText(m, "\x1b+"+text)
	if m.apps.input != text {
		t.Fatal("path intercepted shortcuts")
	}
}

func TestLanguagePersistence(t *testing.T) {
	m := testTUI()
	m.favPath = filepath.Join(t.TempDir(), "tui.json")
	if err := os.WriteFile(m.favPath, []byte(`{"favorites":["old"],"future":9007199254740993}`), 0600); err != nil {
		t.Fatal(err)
	}
	if loadLanguage(m.favPath) != "ru" {
		t.Fatal("default language")
	}
	typeText(m, "Д")
	if loadLanguage(m.favPath) != "en" || !loadFavorites(m.favPath)["old"] {
		t.Fatal("toggle lost settings")
	}
	for _, hint := range []string{"Enter connect", "q quit", "l RU/EN", "a apps", "f favorite"} {
		if !strings.Contains(m.frame(90, 12), hint) {
			t.Fatalf("missing %q", hint)
		}
	}
	if err := saveFavorites(m.favPath, map[string]bool{"new": true}); err != nil {
		t.Fatal(err)
	}
	if loadLanguage(m.favPath) != "en" {
		t.Fatal("favorite reset language")
	}
	m.apps = &appPicker{language: m.language}
	if !strings.Contains(m.frame(90, 12), "[All processes]") {
		t.Fatal("English tabs")
	}
	typeText(m, "+bad/path\r")
	if !strings.Contains(m.apps.msg, "full path") {
		t.Fatal(m.apps.msg)
	}
	typeText(m, "\x1bl")
	if loadLanguage(m.favPath) != "ru" || !strings.Contains(m.frame(90, 12), "[Все процессы]") || !strings.Contains(m.frame(90, 12), "Space выбрать") {
		t.Fatal("Russian picker")
	}
	if code, err := cmdLang(m.favPath, []string{"en"}); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	if code, err := cmdLang(m.favPath, []string{"invalid"}); code != 2 || err == nil {
		t.Fatal("invalid language accepted")
	}
	b, err := os.ReadFile(m.favPath)
	if err != nil || !strings.Contains(string(b), "9007199254740993") || !loadFavorites(m.favPath)["new"] || loadLanguage(m.favPath) != "en" {
		t.Fatal("lost settings", err)
	}
}
