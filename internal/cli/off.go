package cli

import (
	"fmt"

	"incy-cli/internal/bridge"
)

func cmdOff(args []string) (int, error) {
	if len(args) != 0 {
		return 2, fmt.Errorf("usage: incy-cli off")
	}
	st := bridge.ReadStatus()
	if st == nil {
		fmt.Println("incy-cli is off. Other VPN connections are unchanged.")
		return 0, nil
	}
	if err := bridge.Stop(st); err != nil {
		return 1, err
	}
	fmt.Println("disconnected")
	return 0, nil
}
