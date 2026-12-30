package bridge

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type destination struct{ field, tag string }

func (d destination) rule(match string, value any) map[string]any {
	return map[string]any{"type": "field", match: value, d.field: d.tag}
}

// Retain the server's load balancer instead of assuming every server
// has a single outbound tagged "proxy".
func destinations(cfg, routing map[string]any) (map[string]destination, error) {
	dst := map[string]destination{}
	outs, _ := cfg["outbounds"].([]any)
	for _, v := range outs {
		ob, _ := v.(map[string]any)
		tag, _ := ob["tag"].(string)
		if tag == "" {
			continue
		}
		d := destination{"outboundTag", tag}
		switch ob["protocol"] {
		case "freedom":
			dst["direct"] = d
		case "blackhole":
			dst["block"] = d
		case "dns":
		default:
			if tag == "proxy" {
				dst["proxy"] = d
			}
		}
	}
	rules, _ := routing["rules"].([]any)
	for _, v := range rules {
		rule, _ := v.(map[string]any)
		if tag, _ := rule["balancerTag"].(string); tag != "" && rule["network"] == "tcp,udp" {
			dst["proxy"] = destination{"balancerTag", tag}
		}
	}
	if len(dst) != 3 {
		return nil, fmt.Errorf("routing requires direct, block and proxy or balancer destinations")
	}
	return dst, nil
}

func (r *RoutingProfile) Apply(raw string) (string, error) {
	if r == nil {
		return raw, nil
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(raw), &cfg) != nil || cfg == nil {
		return "", fmt.Errorf("routing requires a stored server configuration")
	}
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	if r.HasProfile() {
		if err := r.applyProfile(cfg, routing); err != nil {
			return "", err
		}
	}
	if len(r.processes) > 0 {
		if err := r.applyProcesses(cfg, routing); err != nil {
			return "", err
		}
	}
	b, err := json.Marshal(cfg)
	return string(b), err
}

// The direct rule precedes site/IP rules but leaves DNS and the server's
// fallback (including balancers) intact. configureTUN prepends virtual DNS.
func (r *RoutingProfile) applyProcesses(cfg, routing map[string]any) error {
	outs, _ := cfg["outbounds"].([]any)
	direct := ""
	for _, v := range outs {
		out, _ := v.(map[string]any)
		if out["protocol"] == "freedom" {
			if tag, _ := out["tag"].(string); tag != "" {
				direct = tag
				if tag == "direct" {
					break
				}
			}
		}
	}
	if direct == "" {
		return fmt.Errorf("Per App Proxy requires a direct freedom outbound")
	}
	rules, _ := routing["rules"].([]any)
	i := 0
	for ; i < len(rules); i++ {
		rule, _ := rules[i].(map[string]any)
		if rule["outboundTag"] != "dns_out" && rule["outboundTag"] != "dns" && !isProfileDNS(rule) {
			break
		}
	}
	rule := destination{"outboundTag", direct}.rule("process", r.processes)
	routing["rules"] = slices.Insert(rules, i, any(rule))
	return nil
}

func isProfileDNS(rule map[string]any) bool {
	tags, _ := rule["inboundTag"].([]string)
	return len(tags) == 1 && strings.HasPrefix(tags[0], "incy-dns-")
}

func (r *RoutingProfile) applyProfile(cfg, routing map[string]any) error {
	dst, err := destinations(cfg, routing)
	if err != nil {
		return err
	}
	rules, err := r.configureDNS(cfg, dst)
	if err != nil {
		return err
	}
	groups := map[string]struct{ sites, ips []string }{
		"block": {r.BlockSites, r.BlockIP}, "proxy": {r.ProxySites, r.ProxyIP}, "direct": {r.DirectSites, r.DirectIP},
	}
	for _, name := range strings.Split(r.RouteOrder, "-") {
		g := groups[name]
		if len(g.sites) > 0 {
			rules = append(rules, dst[name].rule("domain", g.sites))
		}
		if len(g.ips) > 0 {
			rules = append(rules, dst[name].rule("ip", g.ips))
		}
	}
	fallback := "proxy"
	if !*r.GlobalProxy {
		fallback = "direct"
	}
	routing["rules"] = append(rules, dst[fallback].rule("network", "tcp,udp"))
	routing["domainStrategy"] = r.DomainStrategy
	return nil
}

func dnsAddress(kind, domain, ip, legacy string) (string, error) {
	if ip == "" {
		ip = legacy
	}
	switch strings.ToLower(kind) {
	case "doh":
		if strings.HasPrefix(domain, "https://") {
			return domain, nil
		}
	case "tcp":
		if ip != "" {
			return "tcp://" + ip, nil
		}
	case "dou", "udp", "":
		if ip != "" {
			return ip, nil
		}
		if kind == "" && domain == "" {
			return "", nil
		}
	}
	return "", fmt.Errorf("unsupported or incomplete DNS settings in routing profile")
}

func (r *RoutingProfile) configureDNS(cfg map[string]any, dst map[string]destination) ([]any, error) {
	remote, err := dnsAddress(r.RemoteDNSType, r.RemoteDNSDomain, r.RemoteDNSIP, r.RemoteDNS)
	if err != nil {
		return nil, err
	}
	domestic, err := dnsAddress(r.DomesticDNSType, r.DomesticDNSDomain, r.DomesticDNSIP, r.DomesticDNS)
	if err != nil {
		return nil, err
	}
	dns, _ := cfg["dns"].(map[string]any)
	if dns == nil {
		dns = map[string]any{}
	}
	if r.DNSHosts != nil {
		dns["hosts"] = r.DNSHosts
		cfg["dns"] = dns
	}
	if remote == "" && domestic == "" {
		return nil, nil
	}
	if remote == "" || domestic == "" {
		return nil, fmt.Errorf("missing remote or domestic DNS server")
	}
	primary, secondary := remote, domestic
	first, second := "proxy", "direct"
	sites := r.DirectSites
	if !*r.GlobalProxy {
		primary, secondary = domestic, remote
		first, second = "direct", "proxy"
		sites = r.ProxySites
	}
	var servers, rules []any
	if len(sites) > 0 {
		servers = append(servers, map[string]any{"address": secondary, "domains": sites, "skipFallback": true, "tag": "incy-dns-" + second})
		rules = append(rules, dst[second].rule("inboundTag", []string{"incy-dns-" + second}))
	}
	servers = append(servers, map[string]any{"address": primary, "tag": "incy-dns-" + first})
	rules = append(rules, dst[first].rule("inboundTag", []string{"incy-dns-" + first}))
	dns["servers"] = servers
	cfg["dns"] = dns
	return rules, nil
}
