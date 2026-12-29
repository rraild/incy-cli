//go:build !linux

package cli

import "errors"

func defaultGateway() string                     { return "" }
func gatewayOn(string, string) (int, error)      { return 2, errors.New("gateway requires Linux") }
func gatewayStatus(string, bool) (string, error) { return "", errors.New("gateway requires Linux") }
func gatewayList(string, bool) (int, error)      { return 2, errors.New("gateway requires Linux") }
func gatewayTUI(string) (int, error)             { return 2, errors.New("gateway requires Linux") }

func cmdGateway(string, []string) (int, error) {
	return 2, errors.New("gateway and relay require Linux")
}
