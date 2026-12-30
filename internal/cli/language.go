package cli

import (
	"encoding/json"
	"fmt"
	"os"
)

type language string

func (l language) tr(ru, en string) string {
	if l == "en" {
		return en
	}
	return ru
}

func loadLanguage(path string) language {
	var st tuiStore
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &st) == nil && st.Language == "en" {
		return "en"
	}
	return "ru"
}

func (l *language) toggleLanguage(path string) string {
	next := language(l.tr("en", "ru"))
	if err := saveTUIField(path, "language", next); err != nil {
		return l.tr("Язык: ", "Language: ") + err.Error()
	}
	*l = next
	return ""
}

func cmdLang(path string, args []string) (int, error) {
	if len(args) > 1 || len(args) == 1 && args[0] != "en" && args[0] != "ru" {
		return 2, fmt.Errorf("usage: incy-cli lang [ru|en]")
	}
	if len(args) == 1 {
		if err := saveTUIField(path, "language", args[0]); err != nil {
			return 1, err
		}
	}
	fmt.Println(loadLanguage(path))
	return 0, nil
}
