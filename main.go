// incy-cli — terminal control for the INCY VPN client.
//
// Reads INCY's own database (servers, subscriptions) and preferences,
// and drives the native incycore (xray-based) engine either in-process
// or through a small daemon, so the tunnel can be managed from a shell.
package main

import (
	"fmt"
	"os"

	"incy-cli/internal/cli"
)

func main() {
	code, err := cli.Run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(code)
}
