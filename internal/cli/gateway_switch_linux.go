package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const gatewayTestURL = "https://www.gstatic.com/generate_204"

func gatewayDir() string { return filepath.Join(os.Getenv("HOME"), ".config", "incy-gateway") }

func lockGateway() (*os.File, error) {
	path := gatewayDir()
	if !filepath.IsAbs(path) {
		return nil, errors.New("absolute HOME required")
	}
	dir, err := os.OpenFile(path, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	info, err := dir.Stat()
	if err != nil || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		dir.Close()
		return nil, errors.New("expected private gateway directory (chmod 700)")
	}
	if unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		dir.Close()
		return nil, errors.New("gateway update already in progress")
	}
	return dir, nil
}

func writeGateway(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".gateway-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func decodeCatalog(data []byte) ([]gatewayProfile, error) {
	var list []gatewayProfile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > catalogLimit || !json.Valid(data) || dec.Decode(&list) != nil || len(list) == 0 {
		return nil, errCatalog
	}
	seen := map[string]bool{}
	for _, p := range list {
		id := p.id()
		if !p.valid() || seen[id] {
			return nil, errCatalog
		}
		seen[id] = true
	}
	return list, nil
}

func importGateway(r io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(r, catalogLimit+1))
	if err != nil {
		return errCatalog
	}
	defer clear(data)
	if _, err := decodeCatalog(data); err != nil {
		return err
	}
	dir, err := lockGateway()
	if err != nil {
		return err
	}
	defer dir.Close()
	// Keep the running service and the previous selection intact during sync.
	return writeGateway(filepath.Join(dir.Name(), "servers.json"), data)
}

type gatewayMenu struct {
	language
	list                    []gatewayProfile
	current, cursor, scroll int
	notice                  string
}

func readGatewayMenu() (gatewayMenu, error) {
	m := gatewayMenu{language: loadLanguage(tuiStorePath())}
	data, err := privateGatewayData(filepath.Join(gatewayDir(), "server.json"), catalogLimit)
	if err != nil {
		return m, err
	}
	active, err := parseGateway(data)
	if err != nil {
		return m, err
	}
	data, err = privateGatewayData(filepath.Join(gatewayDir(), "servers.json"), catalogLimit)
	if err == nil {
		m.list, err = decodeCatalog(data)
	}
	if err != nil && !os.IsNotExist(err) {
		return m, err
	}
	id := active.id()
	for i, p := range m.list {
		if p.id() == id {
			m.current = i
			m.cursor = i
			return m, nil
		}
	}
	m.current = len(m.list)
	m.cursor = m.current
	m.list = append(m.list, active)
	return m, nil
}

func (m gatewayMenu) find(query string) (int, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return m.current, nil
	}
	if n, err := strconv.Atoi(q); err == nil {
		if n >= 1 && n <= len(m.list) {
			return n - 1, nil
		}
		return 0, errors.New("unknown gateway number; see incy-cli ls")
	}
	for _, exact := range []bool{true, false} {
		found := -1
		for i, p := range m.list {
			name := strings.ToLower(p.Name)
			if p.id() == q || name == q || !exact && strings.Contains(name, q) {
				if found != -1 {
					return 0, errors.New("several matches; use a number from incy-cli ls")
				}
				found = i
			}
		}
		if found != -1 {
			return found, nil
		}
	}
	return 0, errors.New("unknown gateway server; see incy-cli ls")
}

func gatewayOn(socket, query string) (int, error) {
	m, err := readGatewayMenu()
	if err != nil {
		return 1, err
	}
	i, err := m.find(query)
	if err != nil {
		return 1, err
	}
	if err := switchGateway(socket, m.list[i]); err != nil {
		return 1, err
	}
	fmt.Println("gateway:", m.list[i].Name)
	return 0, nil
}

func waitGateway(ctx context.Context, socket string) bool {
	for {
		if checkSOCKS("unix", socket) == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Force CONNECT through the candidate's private Unix listener, regardless of
// HTTP_PROXY/NO_PROXY. A successful local handshake alone says nothing about TLS.
func gatewayHTTPS(ctx context.Context, socket string) bool {
	transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: "gateway.local"}),
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, gatewayTestURL, nil)
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}

// The leastPing balancer starts with the fallback until it has the first
// measurements. Give it a second request after the five-second probe window.
func verifyGateway(ctx context.Context, socket string, group bool) bool {
	if !group {
		return gatewayHTTPS(ctx, socket)
	}
	started := time.Now()
	first, cancel := context.WithTimeout(ctx, 6*time.Second)
	ok := gatewayHTTPS(first, socket)
	cancel()
	if ok {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(6*time.Second - time.Since(started)):
		return gatewayHTTPS(ctx, socket)
	}
}

func testGateway(data []byte, group bool) error {
	tmp, err := os.MkdirTemp("", "incy-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	file, socket := filepath.Join(tmp, "server.json"), filepath.Join(tmp, "proxy.sock")
	if err := os.WriteFile(file, data, 0600); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, exe, "gateway", "--config", file, "--socket", socket)
	child.Env = append(os.Environ(), "INCY_CORE_DIR="+filepath.Join(os.Getenv("HOME"), ".local", "lib", "incy-cli"))
	child.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := child.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { child.Wait(); cancel(); close(done) }()
	defer func() { cancel(); <-done }()
	if !waitGateway(ctx, socket) {
		return errors.New("ядро не запустилось, выбор сохранён")
	}
	if !verifyGateway(ctx, socket, group) {
		return errors.New("проверка HTTPS не прошла, выбор сохранён")
	}
	return nil
}

func restartGateway(socket string, group, verify bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "restart", "incy-gateway.service")
	return cmd.Run() == nil && waitGateway(ctx, socket) && (!verify || verifyGateway(ctx, socket, group))
}

func applyGateway(path string, old, next []byte, restart func(verify bool) bool) error {
	if err := writeGateway(path, next); err != nil {
		return err
	}
	if restart(true) {
		return nil
	}
	if writeGateway(path, old) != nil || !restart(false) {
		return errors.New("не удалось восстановить шлюз, проверь incy-gateway.service")
	}
	return errors.New("ошибка запуска, прежний сервер восстановлен")
}

func switchGateway(socket string, p gatewayProfile) error {
	dir, err := lockGateway()
	if err != nil {
		return err
	}
	defer dir.Close()
	path := filepath.Join(dir.Name(), "server.json")
	old, err := privateGatewayData(path, catalogLimit)
	if err != nil {
		return err
	}
	prev, err := parseGateway(old)
	if err != nil {
		return err
	}
	if !p.valid() {
		return errCatalog
	}
	if p.id() == prev.id() && checkSOCKS("unix", socket) == nil {
		return nil
	}
	m, err := readGatewayMenu()
	if err != nil {
		return err
	}
	id := p.id()
	if !slices.ContainsFunc(m.list, func(item gatewayProfile) bool { return item.id() == id }) {
		return errors.New("список изменился, нажми r")
	}
	next, err := json.Marshal(p)
	if err != nil {
		return errCatalog
	}
	group := len(p.Members) > 1
	if err := testGateway(next, group); err != nil {
		return err
	}
	return applyGateway(path, old, next, func(verify bool) bool { return restartGateway(socket, group, verify) })
}
