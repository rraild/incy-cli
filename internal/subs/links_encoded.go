package subs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func parseVMess(body string) (Server, error) {
	decoded, err := decodeBase64([]byte(strings.TrimSpace(body)))
	if err != nil {
		return Server{}, fmt.Errorf("invalid link")
	}
	dec := json.NewDecoder(bytes.NewReader(decoded))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return Server{}, fmt.Errorf("invalid link")
	}
	str := func(keys ...string) string {
		for _, k := range keys {
			v, ok := m[k]
			if !ok || v == nil {
				continue
			}
			switch x := v.(type) {
			case string:
				if strings.TrimSpace(x) != "" {
					return strings.TrimSpace(x)
				}
			case json.Number:
				return x.String()
			case float64:
				return strconv.FormatFloat(x, 'f', -1, 64)
			case bool:
				if x {
					return "1"
				}
			}
		}
		return ""
	}
	address := str("add")
	if address == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	port, err := linkPort(str("port"), 443)
	if err != nil {
		return Server{}, err
	}
	id := str("id")
	if id == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	aid, _ := strconv.Atoi(str("aid"))
	netw := strings.ToLower(str("net", "network"))
	sec := strings.ToLower(str("tls"))
	if sec == "" || sec == "none" {
		sec = "none"
	}
	path := str("path")
	service := ""
	if netw == "grpc" {
		service = path
		path = ""
	}
	s := Server{
		Name: str("ps"), Address: address, Port: port, Protocol: "VMESS",
		UUID: id, AlterID: aid, Method: firstNonEmpty(str("scy", "security"), "auto"),
		Encryption: "none", Network: firstNonEmpty(netw, "tcp"), Security: sec,
		SNI: str("sni"), Fingerprint: str("fp"), ALPN: str("alpn"),
		Host: str("host"), Path: path, ServiceName: service, HeaderType: str("type"),
		AllowInsecure: insecureValue(str("allowInsecure", "insecure")),
	}
	return normalizeServer(s)
}

func parseShadowsocks(line string) (Server, error) {
	raw := line[len("ss://"):]
	name := ""
	if i := strings.Index(raw, "#"); i >= 0 {
		name, _ = url.PathUnescape(raw[i+1:])
		raw = raw[:i]
	}
	query := ""
	if i := strings.Index(raw, "?"); i >= 0 {
		query = raw[i+1:]
		raw = raw[:i]
	}
	raw = strings.TrimSuffix(raw, "/")
	q := queryMap(query)
	if q["plugin"] != "" {
		return Server{}, fmt.Errorf("shadowsocks plugin is not supported")
	}

	var method, password, hostport string
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		userinfo := raw[:at]
		hostport = raw[at+1:]
		ui, err := url.PathUnescape(userinfo)
		if err != nil {
			ui = userinfo
		}
		if !strings.Contains(ui, ":") {
			if b, err := decodeBase64([]byte(ui)); err == nil {
				ui = string(b)
			}
		}
		m, p, ok := strings.Cut(ui, ":")
		if !ok {
			return Server{}, fmt.Errorf("invalid link")
		}
		method, password = m, p
	} else {
		b, err := decodeBase64([]byte(raw))
		if err != nil {
			return Server{}, fmt.Errorf("invalid link")
		}
		ui := strings.TrimSpace(string(b))
		at := strings.LastIndex(ui, "@")
		if at < 0 {
			return Server{}, fmt.Errorf("invalid link")
		}
		m, p, ok := strings.Cut(ui[:at], ":")
		if !ok {
			return Server{}, fmt.Errorf("invalid link")
		}
		method, password = m, p
		hostport = ui[at+1:]
	}
	if i := strings.IndexAny(hostport, "/?"); i >= 0 {
		hostport = hostport[:i]
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return Server{}, fmt.Errorf("invalid link")
	}
	port, err := linkPort(portStr, 0)
	if err != nil {
		return Server{}, err
	}
	method = strings.TrimSpace(method)
	password = strings.TrimSpace(password)
	if method == "" || password == "" {
		return Server{}, fmt.Errorf("invalid link")
	}
	s := Server{
		Name: name, Address: host, Port: port, Protocol: "SHADOWSOCKS",
		Method: method, Password: password, Encryption: "none", Network: "tcp", Security: "none",
	}
	return normalizeServer(s)
}
