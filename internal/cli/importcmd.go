package cli

import (
	"flag"
	"fmt"
	"strings"

	"incy-cli/internal/deep"
)

// cmdImport pushes a config or link into the GUI app via a deep link.
func cmdImport(args []string) (int, error) {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		return 2, fmt.Errorf("usage: incy-cli import <subscription-url|server-link|base64>")
	}
	data := strings.TrimSpace(fs.Arg(0))
	link := "incy://import/" + data
	if err := deep.Open(link); err != nil {
		return 1, fmt.Errorf("не удалось передать данные в INCY Desktop")
	}
	fmt.Println("Данные переданы в INCY Desktop.")
	return 0, nil
}
