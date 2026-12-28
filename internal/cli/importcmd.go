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
	fs.Parse(args)
	if fs.NArg() == 0 {
		return 2, fmt.Errorf("usage: incy import <subscription-url|server-link|base64>")
	}
	data := strings.TrimSpace(fs.Arg(0))
	link := "incy://import/" + data
	if err := deep.Open(link); err != nil {
		return 1, err
	}
	preview := data
	if len(preview) > 72 {
		preview = preview[:69] + "..."
	}
	fmt.Printf("imported via the INCY app: %s\n", preview)
	return 0, nil
}
