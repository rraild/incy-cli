// Package prefs reads and writes INCY's preferences.json while preserving
// keys the Go structs don't model (the file is owned by the GUI app).
package prefs

import (
	"encoding/json"
	"os"
)

// Prefs wraps the raw JSON document with typed access to known fields.
type Prefs struct {
	raw  map[string]json.RawMessage
	path string
}

// View is the typed projection of the fields the CLI cares about.
type View struct {
	SelectedServerID      string `json:"selectedServerId"`
	LastConnectedServerID string `json:"lastConnectedServerId"`
	TunnelMode            string `json:"tunnelMode"`
	SocksPort             int    `json:"socksPort"`
	HTTPPort              int    `json:"httpPort"`
	AutoConnect           bool   `json:"autoConnect"`
	KillSwitch            bool   `json:"killSwitch"`
	PingTestURL           string `json:"pingTestURL"`
	// Routing profile selection owned by the app (read by bridge.LoadRouting).
	RoutingProfilesEnabled bool   `json:"routingProfilesEnabled"`
	SelectedProfileID      string `json:"selectedProfileId"`
}

// Load reads preferences.json. A missing file yields empty prefs, not an error.
func Load(path string) (*Prefs, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Prefs{raw: map[string]json.RawMessage{}, path: path}, nil
		}
		return nil, err
	}
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &Prefs{raw: raw, path: path}, nil
}

// View returns the typed projection.
func (p *Prefs) View() View {
	var v View
	b, _ := json.Marshal(p.raw)
	_ = json.Unmarshal(b, &v)
	return v
}

// Get returns a raw value by key.
func (p *Prefs) Get(key string) (json.RawMessage, bool) {
	v, ok := p.raw[key]
	return v, ok
}

// SetString stores a string value, preserving every other key.
func (p *Prefs) SetString(key, value string) error {
	b, _ := json.Marshal(value)
	p.raw[key] = b
	return p.flush()
}

// SetRaw stores a pre-encoded JSON value.
func (p *Prefs) SetRaw(key string, value json.RawMessage) error {
	p.raw[key] = value
	return p.flush()
}

func (p *Prefs) flush() error {
	out := make(map[string]any, len(p.raw))
	for k, v := range p.raw {
		var val any
		if err := json.Unmarshal(v, &val); err != nil {
			continue
		}
		out[k] = val
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p.path, data, 0o644)
}
