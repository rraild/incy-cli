// Package deep invokes INCY's incy:// deep links on each platform.
package deep

import (
	"os/exec"
	"runtime"
)

// Open hands a deep link URL to the OS so the registered handler
// (the INCY GUI app) picks it up.
func Open(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Wait()
}
