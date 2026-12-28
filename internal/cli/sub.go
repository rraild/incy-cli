package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"unicode"

	"incy-cli/internal/deep"
	"incy-cli/internal/incydb"
)

// cmdSub lists, adds or refreshes subscriptions.
func cmdSub(args []string) (int, error) {
	fs := flag.NewFlagSet("sub", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fmt.Println(subRefreshUsage)
			return 0, nil
		}
		return 2, err
	}
	rest := fs.Args()

	if len(rest) > 0 && rest[0] == "refresh" {
		return cmdSubRefresh(rest[1:])
	}
	if len(rest) > 0 && rest[0] == "add" {
		if len(rest) != 2 {
			return 2, fmt.Errorf("usage: incy-cli sub add <subscription-url>")
		}
		url := strings.TrimSpace(rest[1])
		link := "incy://add/" + url
		if err := deep.Open(link); err != nil {
			return 1, fmt.Errorf("не удалось передать подписку в INCY Desktop")
		}
		fmt.Println("Подписка передана в INCY Desktop.")
		return 0, nil
	}
	if len(rest) != 0 {
		return 2, fmt.Errorf("usage: incy-cli sub [add|refresh]")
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
	if err := listSubscriptions(os.Stdout, subs); err != nil {
		return 1, err
	}
	return 0, nil
}

func subLabel(name string) string {
	if strings.Contains(name, "://") || strings.Contains(name, "?") || strings.TrimSpace(name) == "" {
		return "Подписка"
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
}

func listSubscriptions(out io.Writer, subs []incydb.Subscription) error {
	if len(subs) == 0 {
		_, err := fmt.Fprintln(out, "no subscriptions")
		return err
	}
	w := tabwriter.NewWriter(out, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, " #  NAME\tSERVERS\tENABLED\tID")
	for i, s := range subs {
		enabled := "no"
		if s.IsEnabled {
			enabled = "yes"
		}
		fmt.Fprintf(w, " %2d %s\t%d\t%s\t%.8s\n", i+1, subLabel(s.Name), s.ServersCount, enabled, s.ID)
	}
	return w.Flush()
}
