package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
)

// cmdLS lists the servers stored in the INCY database.
func cmdLS(args []string) (int, error) {
	if mobileDefault() {
		return cmdMobile(append([]string{"ls"}, args...))
	}
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "machine-readable output")
	fs.Parse(args)

	if socket := defaultGateway(); socket != "" {
		return gatewayList(socket, *asJSON)
	}
	db, err := openDB()
	if err != nil {
		return 1, err
	}
	defer db.Close()
	servers, err := db.Servers()
	if err != nil {
		return 1, err
	}

	selected := ""
	if p, err := loadPrefs(); err == nil {
		selected = p.View().SelectedServerID
	}

	if *asJSON {
		type row struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Protocol string `json:"protocol"`
			Address  string `json:"address"`
			Port     int    `json:"port"`
			Latency  int    `json:"latencyMs"`
			Selected bool   `json:"selected"`
			Active   bool   `json:"active"`
			Subs     string `json:"subscriptionId,omitempty"`
		}
		out := make([]row, 0, len(servers))
		for _, s := range servers {
			out = append(out, row{
				ID: s.ID, Name: s.Name, Protocol: s.Protocol,
				Address: s.Address, Port: s.Port, Latency: s.Latency,
				Selected: s.ID == selected, Active: s.IsActive, Subs: s.Subscription,
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(out)
		return 0, nil
	}

	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, " #  NAME\tPROTO\tADDRESS\tLATENCY\tMARKS")
	for i, s := range servers {
		marks := []string{}
		if s.ID == selected {
			marks = append(marks, "selected")
		}
		if s.IsActive {
			marks = append(marks, "active")
		}
		lat := "—"
		if s.Latency >= 0 {
			lat = fmt.Sprintf("%dms", s.Latency)
		}
		fmt.Fprintf(w, " %2d %s\t%s\t%s:%d\t%s\t%s\n",
			i+1, displayServerName(s.Name), s.Protocol, s.Address, s.Port, lat, strings.Join(marks, ", "))
	}
	w.Flush()
	return 0, nil
}

// cmdUse selects a server — the one the GUI app connects to.
func cmdUse(args []string) (int, error) {
	fs := flag.NewFlagSet("use", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), "usage: incy use <server|id|substring>") }
	fs.Parse(args)

	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		fs.Usage()
		return 2, fmt.Errorf("server query required")
	}

	srv, cands, db, err := resolveServer(query)
	if err != nil {
		return 1, err
	}
	defer db.Close()

	p, err := loadPrefs()
	if err != nil {
		return 1, err
	}
	if err := p.SetString("selectedServerId", srv.ID); err != nil {
		return 1, err
	}
	fmt.Printf("selected: %s (%s, %s:%d)\n", displayServerName(srv.Name), srv.Protocol, srv.Address, srv.Port)
	fmt.Printf("          id %s\n", srv.ID)
	fmt.Println("the INCY app now connects to this server; `incy on` uses it by default.")
	_ = cands
	return 0, nil
}
