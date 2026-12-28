package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"incy-cli/internal/paths"
)

const serviceExe = "incy-cli-service.exe"

func ServiceCommand(action string, out io.Writer) error {
	switch action {
	case "status":
		s, err := openService(serviceRights)
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			fmt.Fprintln(out, serviceName+": not installed")
			return nil
		}
		if err != nil {
			return err
		}
		defer s.Close()
		st, err := s.Query()
		if err != nil {
			return err
		}
		dir, err := serviceDir()
		if err != nil {
			return err
		}
		profiles, err := readProfiles(dir)
		if err != nil {
			return err
		}
		state := map[svc.State]string{svc.Running: "running", svc.StartPending: "starting", svc.Stopped: "stopped", svc.StopPending: "stopping"}[st.State]
		fmt.Fprintf(out, "%s: %s (on demand), %d profiles\n", serviceName, state, len(profiles))
		return nil
	case "check":
		s, err := openService(serviceRights)
		if err != nil {
			return err
		}
		defer s.Close()
		if err := s.Start("check"); err != nil {
			return err
		}
		if _, err := awaitService(s, svc.Stopped); err != nil {
			return err
		}
		fmt.Fprintln(out, "Service self-test passed. No VPN started.")
		return nil
	case "install", "refresh", "remove":
		if !windows.GetCurrentProcessToken().IsElevated() {
			if action != "remove" {
				profiles, err := snapshotProfiles()
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "%d eligible profiles. Approve Windows service %s in the UAC prompt.\n", len(profiles), serviceName)
			}
			if err := requestInstall(action); err != nil {
				return err
			}
			return ServiceCommand("status", out)
		}
		return manageService(action)
	default:
		return fmt.Errorf("usage: incy-cli service [install|check|status|refresh|remove]")
	}
}

// Use the normal consent dialog, retaining a handle to collect the
// installer result. Only the three fixed administrative actions reach here.
func requestInstall(action string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	type shellExecuteInfo struct {
		Size, Mask                        uint32
		Window                            uintptr
		Verb, File, Parameters, Directory *uint16
		Show                              int32
		Instance, IDList, Class, ClassKey uintptr
		HotKey                            uint32
		Icon                              uintptr
		Process                           windows.Handle
	}
	info := shellExecuteInfo{
		Mask: 0x40 | 0x100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		Verb: windows.StringToUTF16Ptr("runas"), File: windows.StringToUTF16Ptr(exe),
		Parameters: windows.StringToUTF16Ptr("service " + action), Show: windows.SW_HIDE,
	}
	info.Size = uint32(unsafe.Sizeof(info))
	call := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	ok, _, err := call.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return err
	}
	defer windows.CloseHandle(info.Process)
	if _, err := windows.WaitForSingleObject(info.Process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.Process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("service %s failed (%d); run incy-cli service %s in an administrator terminal for details", action, code, action)
	}
	return nil
}

func serviceACL(sid string) string {
	return fmt.Sprintf("D:P(A;;0xf01ff;;;SY)(A;;0xf01ff;;;BA)(A;;0x%x;;;%s)", serviceRights, sid)
}

func directoryACL(sid string) string {
	// The same account can already read the underlying INCY profiles.
	// Never grant write access to the non-elevated token.
	return "O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;" + sid + ")"
}

func manageService(action string) error {
	dir, err := serviceDir()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if action == "install" {
		if err == nil {
			s.Close()
			return fmt.Errorf("already installed; use service refresh to update profiles")
		}
		if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return err
		}
		return installService(m, dir)
	}
	if err != nil {
		return err
	}
	defer s.Close()
	c, err := s.Config()
	if err != nil {
		return err
	}
	expected := syscall.EscapeArg(filepath.Join(dir, serviceExe)) + " __service"
	if !strings.EqualFold(c.BinaryPathName, expected) {
		return errors.New("unexpected service executable")
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("unexpected service directory")
	}
	info, err := s.Query()
	if err != nil {
		return err
	}
	if info.State != svc.Stopped {
		return errors.New("disconnect incy-cli before modifying the service")
	}
	switch action {
	case "remove":
		if err := s.Delete(); err != nil {
			return err
		}
		return removeServiceFiles(dir)
	case "refresh":
		return writeSnapshot(dir)
	}
	return errors.New("unknown service operation")
}

func installService(m *mgr.Mgr, dir string) error {
	if _, err := serviceLibrary(); err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sid := user.User.Sid.String()
	folder, err := windows.SecurityDescriptorFromString(directoryACL(sid))
	if err != nil {
		return err
	}
	attrs := windows.SecurityAttributes{SecurityDescriptor: folder}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	if err := windows.CreateDirectory(windows.StringToUTF16Ptr(dir), &attrs); err != nil {
		return fmt.Errorf("create protected directory: %w", err)
	}
	installed := false
	defer func() {
		if !installed {
			_ = removeServiceFiles(dir)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	target := filepath.Join(dir, serviceExe)
	if err := copyRegular(exe, target); err != nil {
		return err
	}
	if err := writeSnapshot(dir); err != nil {
		return err
	}

	sd, err := windows.SecurityDescriptorFromString(serviceACL(sid))
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return errors.New("cannot construct service ACL")
	}
	s, err := m.CreateService(serviceName, target, mgr.Config{
		StartType: mgr.StartManual, ErrorControl: mgr.ErrorNormal,
		DisplayName: "Incy CLI Tunnel", Description: "On-demand TUN for approved incy-cli profiles.",
	}, "__service")
	if err != nil {
		return err
	}
	defer s.Close()
	if err := windows.SetSecurityInfo(s.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		_ = s.Delete()
		return fmt.Errorf("set service permissions: %w", err)
	}
	installed = true
	return nil
}

func copyRegular(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 || fi.Size() > 256<<20 {
		return fmt.Errorf("invalid file: %s", filepath.Base(src))
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, f, fi.Size())
	return errors.Join(err, out.Close())
}

func writeSnapshot(dir string) error {
	profiles, err := snapshotProfiles()
	if err != nil {
		return err
	}
	data, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	geo := paths.Detect().GeoDir()
	for _, name := range []string{"geoip.dat", "geosite.dat"} {
		tmp := filepath.Join(dir, name+".new")
		defer os.Remove(tmp)
		if err := copyRegular(filepath.Join(geo, name), tmp); err != nil {
			return err
		}
	}
	tmp := filepath.Join(dir, "profiles.json.new")
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	for _, name := range []string{"geoip.dat", "geosite.dat", "profiles.json"} {
		path := filepath.Join(dir, name)
		if err := os.Rename(path+".new", path); err != nil {
			return err
		}
	}
	return nil
}

func removeServiceFiles(dir string) error {
	for _, file := range []string{"profiles.json", "geoip.dat", "geosite.dat", "current.json", serviceExe} {
		if err := os.Remove(filepath.Join(dir, file)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Remove(dir)
}
