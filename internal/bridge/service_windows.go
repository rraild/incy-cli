package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "IncyCliTunnel"
const connectionRefused = windows.WSAECONNREFUSED
const serviceRights = windows.SERVICE_QUERY_STATUS | windows.SERVICE_START | windows.SERVICE_STOP

func serviceDir() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "Incy CLI"), nil
}

func openService(rights uint32) (*mgr.Service, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(scm)
	h, err := windows.OpenService(scm, windows.StringToUTF16Ptr(serviceName), rights)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Name: serviceName, Handle: h}, nil
}

func ServiceInstalled() bool {
	s, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	s.Close()
	return true
}

func CheckProfile(key string) error {
	s, err := openService(serviceRights)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	s.Close()
	dir, err := serviceDir()
	if err != nil {
		return err
	}
	profiles, err := readProfiles(dir)
	if err != nil {
		return err
	}
	if _, ok := profiles[key]; !ok {
		return errors.New(serviceErrors[2])
	}
	return nil
}

func serviceStatus() *Status {
	s, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return nil
	}
	defer s.Close()
	info, err := s.Query()
	if err != nil || info.State != svc.Running {
		return nil
	}
	dir, err := serviceDir()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "current.json"))
	var st Status
	if err != nil || json.Unmarshal(data, &st) != nil || st.PID != int(info.ProcessId) {
		return nil
	}
	st.Service = true
	return &st
}

// A missing service is the only case where the old interactive UAC
// launch remains appropriate. A broken installation must be visible.
func startService(opts SpawnOpts) (*Status, error) {
	s, err := openService(serviceRights)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if err := s.Start(opts.ProfileKey, strconv.Itoa(opts.SocksPort), strconv.Itoa(opts.HTTPPort)); err != nil {
		return nil, err
	}
	info, err := awaitService(s, svc.Running)
	if err != nil {
		return nil, err
	}
	st := serviceStatus()
	if st == nil || st.PID != int(info.ProcessId) || st.ServerID != opts.ServerID {
		return nil, fmt.Errorf("service did not report the expected profile")
	}
	return st, nil
}

// quit must also detect a running CLI service with a missing current.json.
func stopCLIService() error {
	s, err := openService(windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.Close()
	info, err := s.Query()
	if err != nil || info.State == svc.Stopped {
		return err
	}
	if info.State == svc.StopPending {
		_, err = awaitService(s, svc.Stopped)
		return err
	}
	if info.State == svc.StartPending {
		info, err = awaitService(s, svc.Running)
		if err != nil {
			return err
		}
	}
	return stopService(&Status{PID: int(info.ProcessId)})
}

func stopService(st *Status) error {
	s, err := openService(windows.SERVICE_QUERY_STATUS | windows.SERVICE_STOP)
	if err != nil {
		return err
	}
	defer s.Close()
	info, err := s.Query()
	if err != nil {
		return err
	}
	if info.State == svc.Stopped {
		return nil
	}
	if info.ProcessId != uint32(st.PID) {
		return fmt.Errorf("service connection changed; refresh status")
	}
	if _, err = s.Control(svc.Stop); err != nil {
		return err
	}
	_, err = awaitService(s, svc.Stopped)
	return err
}

func awaitService(s *mgr.Service, want svc.State) (svc.Status, error) {
	for range 250 {
		info, err := s.Query()
		if err != nil {
			return info, err
		}
		if info.State == svc.Stopped && (info.Win32ExitCode != 0 || want != svc.Stopped) {
			code := info.ServiceSpecificExitCode
			if msg := serviceErrors[code]; msg != "" {
				return info, errors.New(msg)
			}
			return info, fmt.Errorf("service stopped (Windows %d, service %d)", info.Win32ExitCode, code)
		}
		if info.State == want {
			return info, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return svc.Status{}, fmt.Errorf("service timeout; check incy-cli service status")
}

var serviceErrors = map[uint32]string{
	1: "service files missing or damaged",
	2: "profile changed or missing; run incy-cli service refresh",
	3: "TUN unavailable: check INCY installation, Wintun and active adapters",
	4: "core startup failed; check the selected profile and ports",
	5: "Windows did not install all TUN routes",
	6: "expected a profile and two distinct ports (1024–65535)",
}

type tunnelHandler struct{}

func RunService() error { return svc.Run(serviceName, tunnelHandler{}) }

func serviceRequest(args []string, profiles approvalSet) (approvedProfile, int, int, uint32) {
	if len(args) != 4 {
		return approvedProfile{}, 0, 0, 6
	}
	p, ok := profiles[args[1]]
	if !ok {
		return approvedProfile{}, 0, 0, 2
	}
	sp, e := strconv.ParseUint(args[2], 10, 16)
	hp, f := strconv.ParseUint(args[3], 10, 16)
	if e != nil || f != nil || sp == hp || sp < 1024 || hp < 1024 {
		return approvedProfile{}, 0, 0, 6
	}
	return p, int(sp), int(hp), 0
}

// StartService delivers only a profile identifier and loopback port
// numbers. No custom command execution, user DLLs or network control port.
func (tunnelHandler) Execute(args []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 20000}
	dir, err := serviceDir()
	if err != nil {
		return true, 1
	}
	profiles, err := readProfiles(dir)
	if err != nil {
		return true, 1
	}
	check := len(args) == 2 && args[1] == "check"
	var p approvedProfile
	var sp, hp int
	if !check {
		var code uint32
		p, sp, hp, code = serviceRequest(args, profiles)
		if code != 0 {
			return true, code
		}
		if CheckTUN() != nil {
			return true, 3
		}
	}
	lib, err := serviceLibrary()
	if err != nil || loadWintun(lib) != nil {
		return true, 3
	}
	core, err := Open(lib)
	if err != nil {
		return true, 3
	}
	defer core.Close()
	version, err := core.Version()
	if err != nil || core.SetAssetsPath(dir) != nil {
		return true, 3
	}
	if check {
		for _, approved := range profiles {
			if _, err := approved.build(10808, 10809); err != nil {
				return true, 1
			}
		}
		changes <- svc.Status{State: svc.StopPending, WaitHint: 2000}
		return false, 0
	}
	cfg, err := p.build(sp, hp)
	if err != nil || core.Start(cfg) != nil {
		return true, 4
	}
	defer core.Stop()
	if waitTUN() != nil {
		return true, 5
	}
	st := Status{PID: os.Getpid(), Mode: "tun", StartedAt: time.Now().Format(time.RFC3339), ServerID: p.ID, ServerName: p.Name, SocksPort: sp, HTTPPort: hp, CoreVersion: version}
	data, err := json.Marshal(st)
	file := filepath.Join(dir, "current.json")
	if err != nil || os.WriteFile(file, data, 0600) != nil {
		return true, 1
	}
	defer os.Remove(file)
	running := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	changes <- running
	for req := range requests {
		switch req.Cmd {
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending, WaitHint: 10000}
			return false, 0
		case svc.Interrogate:
			changes <- running
		}
	}
	return false, 0
}

func serviceLibrary() (string, error) {
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		root, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			continue
		}
		lib := filepath.Join(root, "INCY", "app", "resources", "bin", "incycore.dll")
		if _, err = os.Stat(lib); err == nil {
			return lib, nil
		}
	}
	return "", errors.New("install INCY in Program Files")
}
