package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	path := fs.String("socket", "", "absolute path to the private gateway socket")
	check := fs.Bool("check", false, "check SOCKS5 handshake and exit")
	var config string
	var port int
	var container bool
	if cmd == "gateway" {
		fs.StringVar(&config, "config", "", "private JSON file with server, port, password and optional sni")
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

func gatewayConfig(file, socket string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return "", errors.New("expected a private regular gateway file (chmod 600, max 64 KiB)")
	}
	var s struct {
		Server   string `json:"server"`
		Port     int    `json:"port"`
		Password string `json:"password"`
		SNI      string `json:"sni"`
	}
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(data) > 65536 || !json.Valid(data) {
		return "", errors.New("invalid gateway JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) != nil {
		return "", errors.New("expected server, port, password and optional sni")
	}
	out, err := subs.GatewayOutbound(s.Server, s.Port, s.Password, s.SNI)
	if err != nil {
		return "", err
	}
	// This configuration deliberately has no direct outbound or TCP listener.
	cfg, err := json.Marshal(map[string]any{
		"log": map[string]string{"loglevel": "none"},
		"inbounds": []any{map[string]any{"protocol": "mixed", "listen": socket,
			"settings": map[string]any{"auth": "noauth", "udp": false}}},
		"outbounds": []any{out},
	})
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
