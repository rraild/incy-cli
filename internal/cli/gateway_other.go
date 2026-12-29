//go:build !linux

package cli

import "errors"

func cmdGateway(string, []string) (int, error) {
	return 2, errors.New("gateway and relay require Linux")
}
