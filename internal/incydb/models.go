package incydb

// Server is one VPN server profile as stored in incy.db (servers table).
// Only the fields the CLI needs are modelled; the raw column set is wider.
type Server struct {
	ID           string
	Name         string
	Address      string
	Port         int
	Protocol     string // VLESS, HYSTERIA2, TROJAN, SHADOWSOCKS, SOCKS5, WIREGUARD...
	Network      string
	Security     string
	FullConfig   string // raw xray config JSON for this server
	Subscription string
	IsActive     bool
	Latency      int
	OrderIndex   int
}

// Subscription is one subscription card (subscriptions table).
type Subscription struct {
	ID           string
	Name         string
	URL          string
	ServersCount int
	IsEnabled    bool
	// Traffic and expiry reported by the provider, stored as bytes and a
	// unix timestamp (seconds or milliseconds; 0 means unknown/unlimited).
	Upload, Download, Total, Expire int64
	// FallbackHosts is the provider's fallbackHostsCsv column.
	FallbackHosts string
	LastUpdated   int64 // Unix milliseconds; zero for schemas without this column
}
