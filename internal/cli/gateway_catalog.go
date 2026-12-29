package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"incy-cli/internal/incydb"
)

// Only approved, authenticated proxy outbounds cross the SSH connection.
// Never transfer the database, subscription URLs, listeners or Desktop rules.
type gatewayProfile struct {
	Name    string           `json:"name"`
	Members []map[string]any `json:"members"`
}

const catalogLimit = 8 << 20

var errCatalog = errors.New("invalid or unsupported gateway profile (expected Hysteria2 TLS or VLESS TCP Reality / XHTTP TLS)")

func onlyFields(m map[string]any, fields string) bool {
	if len(m) == 0 {
		return false
	}
	for k, v := range m {
		if k == "" || strings.Contains(k, " ") || !strings.Contains(" "+fields+" ", " "+k+" ") || v == nil {
			return false
		}
	}
	return true
}

func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
func nonempty(v any) bool         { s, _ := v.(string); return strings.TrimSpace(s) != "" }

// Validate again on Linux, including when the service reads server.json.
func gatewayProtocol(out map[string]any) string {
	s, st := object(out["settings"]), object(out["streamSettings"])
	port, _ := s["port"].(float64)
	if !onlyFields(out, "protocol settings streamSettings") || !nonempty(s["address"]) ||
		port < 1 || port > 65535 || float64(int(port)) != port {
		return ""
	}
	tls := object(st["tlsSettings"])
	secure := st["security"] == "tls" && onlyFields(tls, "serverName alpn fingerprint") && nonempty(tls["serverName"])
	switch out["protocol"] {
	case "hysteria":
		hy := object(st["hysteriaSettings"])
		if secure && onlyFields(s, "address port version") && s["version"] == 2.0 &&
			onlyFields(st, "network security tlsSettings hysteriaSettings") && st["network"] == "hysteria" &&
			onlyFields(hy, "version auth udpIdleTimeout") && hy["version"] == 2.0 && nonempty(hy["auth"]) {
			return "hysteria2"
		}
	case "vless":
		if !onlyFields(s, "address port id encryption flow level") || !nonempty(s["id"]) {
			return ""
		}
		switch st["network"] {
		case "tcp", "raw":
			real := object(st["realitySettings"])
			tcp := object(st["tcpSettings"])
			header := object(tcp["header"])
			if st["security"] == "reality" && onlyFields(st, "network security realitySettings tcpSettings") &&
				onlyFields(real, "fingerprint mldsa65Verify publicKey serverName shortId show spiderX") &&
				(real["show"] == nil || real["show"] == false) && nonempty(real["publicKey"]) && nonempty(real["serverName"]) &&
				(st["tcpSettings"] == nil || onlyFields(tcp, "header") && onlyFields(header, "type") && header["type"] == "none") {
				return "vless"
			}
		case "xhttp":
			const fields = "host mode path scMaxEachPostBytes seqPlacement sessionIDPlacement uplinkDataKey " +
				"uplinkDataPlacement uplinkHTTPMethod xPaddingBytes xPaddingKey xPaddingMethod xPaddingObfsMode xPaddingPlacement"
			if secure && onlyFields(st, "network security tlsSettings xhttpSettings") && onlyFields(object(st["xhttpSettings"]), fields) {
				return "vless"
			}
		}
	}
	return ""
}

func (p gatewayProfile) valid() bool {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 512 || plainText(p.Name) != p.Name ||
		strings.Contains(p.Name, "://") || strings.HasPrefix(strings.TrimSpace(p.Name), "{") || len(p.Members) == 0 || len(p.Members) > 256 {
		return false
	}
	for _, m := range p.Members {
		if gatewayProtocol(m) == "" {
			return false
		}
	}
	return true
}

func (p gatewayProfile) id() string {
	raw, _ := json.Marshal(p.Members)
	return fmt.Sprintf("%x", sha256.Sum256(raw))[:20]
}

func (p gatewayProfile) protocol() string {
	if len(p.Members) > 1 {
		return "leastPing"
	}
	return gatewayProtocol(p.Members[0])
}

func desktopCatalog(rows []incydb.Server) ([]gatewayProfile, error) {
	var profiles, extra []gatewayProfile
	for i, r := range rows {
		var cfg struct {
			Outbounds []map[string]any
			Routing   struct {
				Balancers []struct {
					Selector []string
					Strategy struct{ Type string }
				}
			}
		}
		bad := fmt.Errorf("Desktop row %d: %w", i+1, errCatalog)
		if json.Unmarshal([]byte(r.FullConfig), &cfg) != nil {
			return nil, bad
		}
		p := gatewayProfile{Name: strings.TrimSpace(plainText(r.Name))}
		groups := cfg.Routing.Balancers
		if len(groups) > 0 && (len(groups) != 1 || groups[0].Strategy.Type != "leastPing" || len(groups[0].Selector) != 1 || groups[0].Selector[0] == "") {
			return nil, bad
		}
		for _, out := range cfg.Outbounds {
			tag, _ := out["tag"].(string)
			if len(groups) > 0 {
				if !strings.HasPrefix(tag, groups[0].Selector[0]) {
					continue
				}
			} else if out["protocol"] == "freedom" || out["protocol"] == "blackhole" || out["protocol"] == "dns" {
				continue
			}
			delete(out, "tag")
			real := object(object(out["streamSettings"])["realitySettings"])
			if real["mldsa65Verify"] == nil || real["mldsa65Verify"] == "" {
				delete(real, "mldsa65Verify")
			}
			p.Members = append(p.Members, out)
		}
		if !p.valid() || len(groups) == 0 && len(p.Members) != 1 {
			return nil, bad
		}
		profiles = append(profiles, p)
		if len(p.Members) > 1 {
			for j, m := range p.Members {
				extra = append(extra, gatewayProfile{fmt.Sprintf("%s · #%d", p.Name, j+1), []map[string]any{m}})
			}
		}
	}
	// Keep Desktop order and names, then expose group-only members once.
	seen := map[string]bool{}
	var list []gatewayProfile
	for _, p := range append(profiles, extra...) {
		if id := p.id(); !seen[id] {
			seen[id] = true
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return nil, errCatalog
	}
	return list, nil
}

func syncGateway(host string) (int, error) {
	if !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.@-]*$`).MatchString(host) {
		return 2, errors.New("expected an SSH host alias or user@host")
	}
	db, err := openDB()
	if err != nil {
		return 1, err
	}
	rows, err := db.Servers()
	db.Close()
	if err != nil {
		return 1, err
	}
	list, err := desktopCatalog(rows)
	if err != nil {
		return 1, err
	}
	data, err := json.Marshal(list)
	if err != nil || len(data) > catalogLimit {
		return 1, errCatalog
	}
	defer clear(data)
	cmd := exec.Command("ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", host, "~/.local/bin/incy-cli gateway import")
	cmd.Stdin = bytes.NewReader(data)
	if cmd.Run() != nil {
		return 1, errors.New("gateway sync failed; check SSH host key, access and remote CLI version")
	}
	fmt.Printf("Gateway profiles synchronized: %d\n", len(list))
	return 0, nil
}
