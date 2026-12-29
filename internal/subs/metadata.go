package subs

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// UserInfo is the provider-reported traffic quota.
type UserInfo struct {
	Upload   int64
	Download int64
	Total    int64
	Expire   int64
}

// Meta is subscription metadata found in response headers or #-lines.
type Meta struct {
	UserInfo    UserInfo
	HasUserInfo bool

	ProfileTitle   string
	SupportURL     string
	WebPageURL     string
	AnnounceURL    string
	Announce       string
	UpdateInterval string // raw provider value; units are provider-specific
}

// ParseUserInfo parses the Subscription-Userinfo header.
func ParseUserInfo(header string) (UserInfo, bool) {
	var ui UserInfo
	ok := false
	for _, part := range strings.Split(header, ";") {
		k, v, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "upload":
			ui.Upload, ok = n, true
		case "download":
			ui.Download, ok = n, true
		case "total":
			ui.Total, ok = n, true
		case "expire":
			ui.Expire, ok = n, true
		}
	}
	return ui, ok
}

func parseHeaders(h http.Header, meta *Meta) {
	if h == nil {
		return
	}
	if v := strings.TrimSpace(h.Get("Subscription-Userinfo")); v != "" {
		if ui, ok := ParseUserInfo(v); ok {
			meta.UserInfo = ui
			meta.HasUserInfo = true
		}
	}
	setMeta(&meta.ProfileTitle, decodeMaybeURL(h.Get("Profile-Title")))
	setMeta(&meta.SupportURL, decodeMaybeURL(h.Get("Support-Url")))
	setMeta(&meta.WebPageURL, decodeMaybeURL(h.Get("Profile-Web-Page-Url")))
	setMeta(&meta.AnnounceURL, decodeMaybeURL(h.Get("Announce-Url")))
	setMeta(&meta.Announce, decodeMaybeURL(h.Get("Announce")))
	if v := strings.TrimSpace(h.Get("Profile-Update-Interval")); v != "" && meta.UpdateInterval == "" {
		meta.UpdateInterval = v
	}
}

func parseMetaLine(line string, meta *Meta) {
	body := strings.TrimSpace(strings.TrimPrefix(line, "#"))
	k, v, found := strings.Cut(body, ":")
	if !found {
		return
	}
	v = decodeMaybeURL(v)
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "support-url":
		setMeta(&meta.SupportURL, v)
	case "announce-url":
		setMeta(&meta.AnnounceURL, v)
	case "announce":
		setMeta(&meta.Announce, v)
	case "profile-title":
		setMeta(&meta.ProfileTitle, v)
	case "profile-web-page-url":
		setMeta(&meta.WebPageURL, v)
	case "profile-update-interval":
		if meta.UpdateInterval == "" {
			meta.UpdateInterval = strings.TrimSpace(v)
		}
	}
}

func setMeta(dst *string, v string) {
	v = strings.TrimSpace(v)
	if v != "" {
		*dst = v
	}
}

func decodeMaybeURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(s), "base64:") {
		if b, err := decodeBase64([]byte(s[len("base64:"):])); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	if strings.Contains(s, "%") {
		if u, err := url.QueryUnescape(s); err == nil {
			return u
		}
	}
	return s
}
