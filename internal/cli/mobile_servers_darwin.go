package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only expose display fields. Source records contain credentials.
type mobileServer struct {
	id, fingerprint string
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	Latency         int    `json:"latencyMs,omitempty"`
	Selected        bool   `json:"selected"`
}

var errMobileList = errors.New("INCY server list unavailable; open INCY and refresh")

func readMobileFile(dir, name string, limit int64, dst any) error {
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return errMobileList
	}
	f, err := os.Open(path)
	if err != nil {
		return errMobileList
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	defer clear(b)
	if err != nil || int64(len(b)) > limit || json.Unmarshal(b, dst) != nil {
		return errMobileList
	}
	return nil
}

func mobileStore() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errMobileList
	}
	return filepath.Join(home, "Library", "Group Containers", "group.llc.itdev.incy", "ProtectedStorage"), nil
}

// Recognize a saved full configuration without retaining its contents.
type mobileConfigPresent bool

func (p *mobileConfigPresent) UnmarshalJSON(b []byte) error {
	*p = len(b) > 2 && b[0] == '"'
	return nil
}

func mobileServers() ([]mobileServer, error) {
	dir, err := mobileStore()
	if err != nil {
		return nil, err
	}
	var records []struct {
		ID           string              `json:"id"`
		Subscription string              `json:"subscriptionId"`
		Full         mobileConfigPresent `json:"fullConfigJson"`
		Name         string              `json:"name"`
		Protocol     string              `json:"proxyProtocol"`
		Latency      int                 `json:"latency"`
	}
	if readMobileFile(dir, "saved_configs.json", 32<<20, &records) != nil || records == nil {
		return nil, errMobileList
	}
	var selectedID string
	if readMobileFile(dir, selectionID, 4096, &selectedID) != nil {
		selectedID = ""
	}
	servers := make([]mobileServer, 0, len(records))
	for _, r := range records {
		name := strings.TrimSpace(plainText(r.Name))
		if name == "" || strings.Contains(name, "://") || strings.HasPrefix(name, "{") {
			name = "—"
		}
		proto := strings.ToLower(r.Protocol)
		switch proto {
		case "vless", "vmess", "trojan", "shadowsocks", "ss", "hysteria", "hysteria2", "hy2", "socks", "socks5", "wireguard", "awg", "custom", "json":
		default:
			proto = "—"
		}
		if r.Latency < 1 || r.Latency >= 10000 {
			r.Latency = 0
		}
		s := mobileServer{id: r.ID, Name: name, Protocol: proto, Latency: r.Latency, Selected: r.ID != "" && r.ID == selectedID}
		if bool(r.Full) && name == r.Name && mobileUUID.MatchString(r.Subscription) && mobileUUID.MatchString(r.ID) {
			s.fingerprint = r.Subscription + ":fullconfig:" + strings.ToLower(name)
		}
		servers = append(servers, s)
	}
	return servers, nil
}

func (s mobileServer) line(index, width int) string {
	mark, lat := " ", "—"
	if s.Selected {
		mark = "*"
	}
	if s.Latency > 0 {
		lat = fmt.Sprintf("%d ms", s.Latency)
	}
	prefix := fmt.Sprintf("%s %2d  ", mark, index+1)
	name := displayServerName(s.Name)
	if width < 42 {
		return prefix + name
	}
	nameW := max(1, width-len(prefix)-22)
	return prefix + fit(name, nameW) + "  " + fit(s.Protocol, 12) + " " + fit(lat, 7)
}

func printMobileServers(asJSON bool) (int, error) {
	servers, err := mobileServers()
	if err != nil {
		return 1, err
	}
	if asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(servers); err != nil {
			return 1, err
		}
		return 0, nil
	}
	fmt.Printf("INCY · %d servers · * selected · saved latency\n", len(servers))
	for i, s := range servers {
		fmt.Println(s.line(i, 78))
	}
	return 0, nil
}
