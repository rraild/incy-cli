package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"incy-cli/internal/deep"
)

// cmdSub lists subscriptions or adds one through the GUI app.
func cmdSub(args []string) (int, error) {
	fs := flag.NewFlagSet("sub", flag.ContinueOnError)
	fs.Parse(args)
	rest := fs.Args()

	if len(rest) > 0 && rest[0] == "refresh" {
		return cmdSubRefresh(rest[1:])
	}
	if len(rest) > 0 && rest[0] == "add" {
		if len(rest) < 2 {
			return 2, fmt.Errorf("usage: incy sub add <subscription-url>")
		}
		url := strings.TrimSpace(rest[1])
		link := "incy://add/" + url
		if err := deep.Open(link); err != nil {
			return 1, err
		}
		fmt.Printf("added via the INCY app: %s\n", url)
		return 0, nil
	}

	db, err := openDB()
	if err != nil {
		return 1, err
	}
	defer db.Close()
	subs, err := db.Subscriptions()
	if err != nil {
		return 1, err
	}
	if len(subs) == 0 {
		fmt.Println("no subscriptions")
		return 0, nil
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, " #  NAME\tSERVERS\tENABLED\tURL")
	for i, s := range subs {
		enabled := "no"
		if s.IsEnabled {
			enabled = "yes"
		}
		fmt.Fprintf(w, " %2d %s\t%d\t%s\t%s\n", i+1, s.Name, s.ServersCount, enabled, s.URL)
	}
	w.Flush()
	return 0, nil
}
