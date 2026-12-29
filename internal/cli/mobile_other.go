//go:build !darwin

package cli

import "fmt"

func cmdMobile([]string) (int, error) {
	return 1, fmt.Errorf("INCY for iPhone/iPad is supported on macOS only")
}
