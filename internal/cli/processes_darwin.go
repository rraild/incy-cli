package cli

import (
	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

func processPaths() ([]string, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	h, err := purego.Dlopen("/usr/lib/libproc.dylib", purego.RTLD_LOCAL|purego.RTLD_NOW)
	if err != nil {
		return nil, err
	}
	defer purego.Dlclose(h)
	addr, err := purego.Dlsym(h, "proc_pidpath")
	if err != nil {
		return nil, err
	}
	var pidPath func(int32, *byte, uint32) int32
	purego.RegisterFunc(&pidPath, addr)
	var out []string
	var buf [4096]byte // PROC_PIDPATHINFO_MAXSIZE
	for _, p := range procs {
		if n := pidPath(p.Proc.P_pid, &buf[0], uint32(len(buf))); n > 0 && n <= int32(len(buf)) {
			out = append(out, unix.ByteSliceToString(buf[:n]))
		}
	}
	return out, nil
}
