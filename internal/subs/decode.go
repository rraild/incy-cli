package subs

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// MaxBody is the largest subscription response the CLI will decode.
const MaxBody = 8 << 20

// DecodeBody normalises a subscription payload: plain text, base64, gzip,
// the base64:/gzip:/base64:gzip:/gzip:base64: prefixes, or raw gzip bytes.
func DecodeBody(raw []byte) (string, error) {
	data := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(data) == 0 {
		return "", fmt.Errorf("empty subscription body")
	}

	lower := strings.ToLower(string(data[:min(len(data), 24)]))
	switch {
	case strings.HasPrefix(lower, "base64:gzip:"):
		b, err := decodeBase64(data[len("base64:gzip:"):])
		if err != nil {
			return "", fmt.Errorf("invalid base64 subscription body")
		}
		b, err = gunzip(b)
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		return decodedBytesToText(b)
	case strings.HasPrefix(lower, "gzip:base64:"):
		b, err := gunzip(data[len("gzip:base64:"):])
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		text, err := decodeBase64String(string(b))
		if err != nil {
			return "", fmt.Errorf("invalid base64 subscription body")
		}
		return decodedBytesToText([]byte(text))
	case strings.HasPrefix(lower, "base64:"):
		b, err := decodeBase64(data[len("base64:"):])
		if err != nil {
			return "", fmt.Errorf("invalid base64 subscription body")
		}
		return decodedBytesToText(b)
	case strings.HasPrefix(lower, "gzip:"):
		b, err := gunzip(data[len("gzip:"):])
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		return maybeBase64Text(b)
	}
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		b, err := gunzip(data)
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
		return maybeBase64Text(b)
	}
	return maybeBase64Text(data)
}

func decodedBytesToText(b []byte) (string, error) {
	if len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b {
		var err error
		b, err = gunzip(b)
		if err != nil {
			return "", fmt.Errorf("invalid gzip subscription body")
		}
	}
	text := strings.TrimSpace(string(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})))
	if text == "" {
		return "", fmt.Errorf("empty subscription body")
	}
	return text, nil
}

func maybeBase64Text(data []byte) (string, error) {
	text := strings.TrimSpace(string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})))
	if text == "" {
		return "", fmt.Errorf("empty subscription body")
	}
	if strings.Contains(text, "://") || strings.HasPrefix(text, "#") {
		return text, nil
	}
	if looksBase64(text) {
		if b, err := decodeBase64([]byte(text)); err == nil {
			return decodedBytesToText(b)
		}
	}
	return text, nil
}

func looksBase64(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '/', r == '-', r == '_', r == '=':
			n++
		default:
			return false
		}
	}
	return n > 0
}

func decodeBase64String(s string) (string, error) {
	b, err := decodeBase64([]byte(s))
	return string(b), err
}

func decodeBase64(data []byte) ([]byte, error) {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(data))
	if s == "" {
		return nil, fmt.Errorf("empty base64")
	}
	// Normalise URL-safe alphabet for decoders that only accept standard one.
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	s = strings.TrimRight(s, "=")
	encodings := []*base64.Encoding{
		base64.RawStdEncoding,
		base64.RawURLEncoding,
	}
	if pad := len(s) % 4; pad != 0 {
		if pad == 1 {
			return nil, fmt.Errorf("invalid base64 length")
		}
		s += strings.Repeat("=", 4-pad)
		encodings = []*base64.Encoding{base64.StdEncoding, base64.URLEncoding}
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("invalid base64")
}

func gunzip(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(out) > MaxBody {
		return nil, fmt.Errorf("decompressed subscription is too large")
	}
	return out, nil
}
