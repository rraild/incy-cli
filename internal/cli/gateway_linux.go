package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"incy-cli/internal/bridge"
	"incy-cli/internal/subs"
)

func cmdGateway(cmd string, args []string) (int, error) {
	if cmd == "gateway" && len(args) == 1 && args[0] == "import" {
		return gatewayExit(importGateway(os.Stdin))
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	path := fs.String("socket", "", "absolute path to the private gateway socket")
	check := fs.Bool("check", false, "check SOCKS5 handshake and exit")
	var config string
	var port int
	var container bool
	if cmd == "gateway" {
		fs.StringVar(&config, "config", "", "private gateway profile or Hysteria2 server JSON")
	} else {
		fs.IntVar(&port, "port", 18081, "local TCP port")
		fs.BoolVar(&container, "container", false, "listen on the private Docker network (no published ports)")
	}
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if fs.NArg() != 0 || cmd == "relay" && (port < 1 || port > 65535) || cmd == "gateway" && !*check && config == "" {
		fs.Usage()
		return 2, nil
	}
	if cmd == "relay" && *check {
		return gatewayExit(checkSOCKS("tcp4", fmt.Sprintf("127.0.0.1:%d", port)))
	}
	if !filepath.IsAbs(*path) || filepath.Clean(*path) != *path || len(*path) > 107 || strings.ContainsAny(*path, "\x00,\r\n") {
		return 2, errors.New("--socket must be a clean absolute Unix socket path")
	}
	if *check {
		return gatewayExit(checkSOCKS("unix", *path))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if cmd == "relay" {
		return gatewayExit(runRelay(ctx, *path, port, container))
	}
	return gatewayExit(runGateway(ctx, config, *path))
}

func gatewayExit(err error) (int, error) {
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func privateGatewayData(file string, limit int64) ([]byte, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > limit || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("expected a private gateway file (chmod 600)")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit || !json.Valid(data) {
		return nil, errCatalog
	}
	return data, nil
}

func parseGateway(data []byte) (gatewayProfile, error) {
	var p gatewayProfile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) == nil && p.valid() {
		return p, nil
	}
	var s struct {
		Server   string `json:"server"`
		Port     int    `json:"port"`
		Password string `json:"password"`
		SNI      string `json:"sni"`
	}
	dec = json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > 65536 || dec.Decode(&s) != nil {
		return gatewayProfile{}, errCatalog
	}
	out, err := subs.GatewayOutbound(s.Server, s.Port, s.Password, s.SNI)
	if err != nil {
		return gatewayProfile{}, err
	}
	delete(out, "tag")
	// Canonical numeric types for comparing legacy and Desktop profiles.
	raw, _ := json.Marshal(out)
	var member map[string]any
	if json.Unmarshal(raw, &member) != nil {
		return gatewayProfile{}, errCatalog
	}
	return gatewayProfile{"INCY gateway", []map[string]any{member}}, nil
}

func gatewayConfig(file, socket string) (string, error) {
	data, err := privateGatewayData(file, catalogLimit)
	if err != nil {
		return "", err
	}
	p, err := parseGateway(data)
	if err != nil {
		return "", err
	}
	outs := make([]map[string]any, len(p.Members))
	for i, m := range p.Members {
		outs[i] = maps.Clone(m)
		outs[i]["tag"] = fmt.Sprintf("vpn-%d", i)
	}
	// This configuration deliberately has no direct outbound or TCP listener.
	config := map[string]any{
		"log": map[string]string{"loglevel": "none"},
		"inbounds": []any{map[string]any{"protocol": "mixed", "listen": socket,
			"settings": map[string]any{"auth": "noauth", "udp": false}}},
		"outbounds": outs,
	}
	if len(outs) > 1 {
		config["routing"] = map[string]any{
			"balancers": []any{map[string]any{"tag": "auto", "selector": []string{"vpn-"}, "strategy": map[string]string{"type": "leastPing"}, "fallbackTag": "vpn-0"}},
			"rules":     []any{map[string]string{"type": "field", "network": "tcp,udp", "balancerTag": "auto"}},
		}
		config["burstObservatory"] = map[string]any{"subjectSelector": []string{"vpn-"}, "pingConfig": map[string]any{"destination": gatewayTestURL, "httpMethod": "GET", "interval": "30s", "sampling": 1, "timeout": "5s"}}
	}
	cfg, err := json.Marshal(config)
	return string(cfg), err
}

func runGateway(ctx context.Context, file, socket string) error {
	cfg, err := gatewayConfig(file, socket)
	if err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(socket))
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("socket directory must be owned by the service user and private (chmod 700)")
	}
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock gateway directory: %w", err)
	}
	if st, err := os.Lstat(socket); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return errors.New("refusing to replace a non-socket")
		}
		if err := removeStaleSocket(socket); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	lib, err := bridge.LocateCore("")
	if err != nil {
		return err
	}
	core, err := bridge.Open(lib)
	if err != nil {
		return err
	}
	defer core.Close()
	// Native errors may contain credentials or fragments of the configuration.
	if core.Start(cfg) != nil {
		return errors.New("INCY gateway start failed; check server settings and core version")
	}
	defer core.Stop()
	if err := os.Chmod(socket, 0600); err != nil {
		return err
	}
	if err := checkSOCKS("unix", socket); err != nil {
		return err
	}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			if !core.IsRunning() {
				return errors.New("INCY gateway stopped")
			}
			if err := checkSOCKS("unix", socket); err != nil {
				return err
			}
		}
	}
}
