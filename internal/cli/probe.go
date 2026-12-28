package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
)

// probeStep is one step of the native-core probe.
type probeStep struct {
	name string
	run  func() (string, error)
}

// cmdProbe walks the native core step by step, printing before/after each
// call to stderr so a crash pinpoints the exact export.
//
//	incy __probe            # all steps
//	incy __probe open       # stop after step "open"
func cmdProbe(args []string) (int, error) {
	fs := flag.NewFlagSet("__probe", flag.ContinueOnError)
	until := fs.String("until", "", "stop after this step")
	first := fs.String("first", "", "raw single-call diagnostic (export name)")
	seq := fs.String("seq", "", "comma-separated raw call sequence")
	threadPerCall := fs.Bool("thread", false, "run each raw call on a fresh locked thread")
	fs.Parse(args)

	p := paths.Detect()
	lib, err := bridge.LocateCore("")
	if err != nil {
		return 1, err
	}

	// runRaw executes one raw export call, optionally on a dedicated
	// locked OS thread (fresh TLS state for the DLL runtime).
	runRaw := func(name string, args ...any) error {
		r := func() (uintptr, error) { return bridge.RawCall(lib, name, args...) }
		if !*threadPerCall {
			_, err := r()
			return err
		}
		done := make(chan error, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			_, err := r()
			done <- err
		}()
		return <-done
	}
	// runRawRet is runRaw returning the first return register.
	runRawRet := func(name string, args ...any) (uintptr, error) {
		r := func() (uintptr, error) { return bridge.RawCall(lib, name, args...) }
		if !*threadPerCall {
			return r()
		}
		type res struct {
			p   uintptr
			err error
		}
		done := make(chan res, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			p, err := r()
			done <- res{p, err}
		}()
		got := <-done
		return got.p, got.err
	}

	// resolveCfg returns the selected server's raw full config.
	resolveCfg := func() (string, error) {
		srv, _, db, e := resolveServer("")
		if e != nil {
			return "", e
		}
		defer db.Close()
		return srv.FullConfig, nil
	}

	rawStep := func(name string) error {
		fmt.Fprintf(os.Stderr, "[raw] %-28s ... ", name)
		var rawErr error
		switch name {
		case "pingproxy", "IncycorePingProxy":
			var ms int64
			srv, _, db, e := resolveServer("")
			if e != nil {
				return e
			}
			defer db.Close()
			rawErr = runRaw("IncycorePingProxy", 3,
				fmt.Sprintf("%s:%d", srv.Address, srv.Port),
				"https://www.gstatic.com/generate_204", &ms)
			fmt.Fprintf(os.Stderr, "ms=%d ", ms)
		case "pingcfg", "IncycorePingConfig":
			cfg, e := resolveCfg()
			if e != nil {
				return e
			}
			var ms int64
			r, e := runRawRet("IncycorePingConfig", cfg, 5,
				"https://www.gstatic.com/generate_204", "", &ms)
			rawErr = e
			fmt.Fprintf(os.Stderr, "ms=%d ret=0x%x msg=%q ", ms, r, bridge.RawString(r))
		case "pingcfg2", "IncycorePingConfig2":
			// Same, but proxyAddr = the server's own host:port.
			cfg, e := resolveCfg()
			if e != nil {
				return e
			}
			srv, _, db, e2 := resolveServer("")
			if e2 != nil {
				return e2
			}
			defer db.Close()
			var ms int64
			r, e := runRawRet("IncycorePingConfig", cfg, 5,
				"https://www.gstatic.com/generate_204",
				fmt.Sprintf("%s:%d", srv.Address, srv.Port), &ms)
			rawErr = e
			fmt.Fprintf(os.Stderr, "ms=%d ret=0x%x ", ms, r)
		case "pingcfg3", "IncycorePingConfig3":
			// Inbounds stripped: the GUI owns 10808/10809, so a raw
			// fullConfig ping dies with WSAEADDRINUSE (os error 10048).
			cfg, e := resolveCfg()
			if e != nil {
				return e
			}
			var m map[string]any
			if e := json.Unmarshal([]byte(cfg), &m); e != nil {
				return e
			}
			delete(m, "inbounds")
			b, _ := json.Marshal(m)
			var ms int64
			r, e := runRawRet("IncycorePingConfig", string(b), 5,
				"https://www.gstatic.com/generate_204", "", &ms)
			rawErr = e
			fmt.Fprintf(os.Stderr, "ms=%d ret=0x%x msg=%q ", ms, r, bridge.RawString(r))
		case "pingrun", "IncycorePingRun":
			// Daemon replica: start the core, then ping on top of it
			// with both the raw and the built (stripped) configs.
			cfg, e := resolveCfg()
			if e != nil {
				return e
			}
			srv, _, db, e2 := resolveServer("")
			if e2 != nil {
				return e2
			}
			defer db.Close()
			built, e3 := bridge.BuildConfig(cfg, bridge.MinimalServer{
				Name: srv.Name, Address: srv.Address, Port: srv.Port,
				Network: srv.Network, Security: srv.Security, Protocol: srv.Protocol,
			}, bridge.Options{SocksPort: 20808, HTTPPort: 20809})
			if e3 != nil {
				return e3
			}
			_ = runRaw("IncycoreSetAssetsPath", p.GeoDir())
			if e4 := runRaw("IncycoreXrayStart", built); e4 != nil {
				return e4
			}
			ping := func(label, cfgStr, proxyAddr string) {
				var ms int64
				r, _ := runRawRet("IncycorePingConfig", cfgStr, 5,
					"https://www.gstatic.com/generate_204", proxyAddr, &ms)
				fmt.Fprintf(os.Stderr, "%s: ms=%d ret=0x%x msg=%q  ",
					label, ms, r, bridge.RawString(r))
			}
			ping("raw", bridge.StripInbounds(cfg), "")
			ping("built", bridge.StripInbounds(built), "")
			ping("proxy", bridge.StripInbounds(built), "127.0.0.1:20808")
			_ = runRaw("IncycoreXrayStop")
		case "pingcfgs", "IncycorePingConfigs":
			cfg, e := resolveCfg()
			if e != nil {
				return e
			}
			r, e := runRawRet("IncycorePingConfigs", cfg, 5,
				"https://www.gstatic.com/generate_204")
			rawErr = e
			fmt.Fprintf(os.Stderr, "ret=0x%x json=%s ", r, bridge.RawString(r))
		case "assets", "IncycoreSetAssetsPath":
			rawErr = runRaw("IncycoreSetAssetsPath", p.GeoDir())
		default:
			rawErr = runRaw(name)
		}
		if rawErr != nil {
			fmt.Fprintf(os.Stderr, "ERR %v\n", rawErr)
			return rawErr
		}
		fmt.Fprintf(os.Stderr, "ok\n")
		return nil
	}

	if *seq != "" {
		for _, name := range strings.Split(*seq, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if err := rawStep(name); err != nil {
				return 1, err
			}
		}
		return 0, nil
	}

	if *first != "" {
		return 0, rawStep(*first)
	}

	var core bridge.Core
	steps := []probeStep{
		{"open", func() (string, error) {
			c, err := bridge.Open(lib)
			core = c
			return lib, err
		}},
		{"assets", func() (string, error) {
			return p.GeoDir(), core.SetAssetsPath(p.GeoDir())
		}},
		{"version", func() (string, error) {
			v, err := core.Version()
			return v, err
		}},
		{"running", func() (string, error) {
			return fmt.Sprint(core.IsRunning()), nil
		}},
		{"ping", func() (string, error) {
			srv, _, db, err := resolveServer("")
			if err != nil {
				return "", err
			}
			defer db.Close()
			ms, err := core.Ping(fmt.Sprintf("%s:%d", srv.Address, srv.Port),
				"https://www.gstatic.com/generate_204", 3)
			_ = ms
			return srv.Name, err
		}},
		{"start", func() (string, error) {
			srv, _, db, err := resolveServer("")
			if err != nil {
				return "", err
			}
			defer db.Close()
			cfg, err := bridge.BuildConfig(srv.FullConfig, bridge.MinimalServer{
				Name: srv.Name, Address: srv.Address, Port: srv.Port,
				Network: srv.Network, Security: srv.Security, Protocol: srv.Protocol,
			}, bridge.Options{SocksPort: 20808, HTTPPort: 20809})
			if err != nil {
				return "", err
			}
			err = core.Start(cfg)
			return srv.Name, err
		}},
		{"verify", func() (string, error) {
			return fmt.Sprint("running=", core.IsRunning()), nil
		}},
		{"stop", func() (string, error) {
			return "", core.Stop()
		}},
	}

	for _, st := range steps {
		fmt.Fprintf(os.Stderr, "[probe] %-8s ... ", st.name)
		info, err := st.run()
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERR %v\n", err)
			if *until == "" {
				return 1, err
			}
			if *until == st.name {
				return 0, nil
			}
			return 1, err
		}
		fmt.Fprintf(os.Stderr, "ok (%s)\n", info)
		if *until == st.name {
			return 0, nil
		}
	}
	return 0, nil
}
