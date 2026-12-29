package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"incy-cli/internal/incydb"
)

const testHy = `{"tag":"pool-1","protocol":"hysteria","settings":{"address":"a.example.test","port":443,"version":2},"streamSettings":{"network":"hysteria","security":"tls","tlsSettings":{"serverName":"a.example.test","alpn":["h3"]},"hysteriaSettings":{"version":2,"auth":"fake-auth","udpIdleTimeout":60}}}`
const testReality = `{"tag":"pool-2","protocol":"vless","settings":{"address":"b.example.test","port":443,"id":"test-id"},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"serverName":"b.example.test","publicKey":"test-public","mldsa65Verify":null}}}`
const testXHTTP = `{"tag":"proxy","protocol":"vless","settings":{"address":"c.example.test","port":443,"id":"test-id"},"streamSettings":{"network":"xhttp","security":"tls","tlsSettings":{"serverName":"c.example.test"},"xhttpSettings":{"path":"/test"}}}`

func sampleCatalog(t *testing.T) []gatewayProfile {
	t.Helper()
	rows := []incydb.Server{
		{Name: "Группа", FullConfig: `{"outbounds":[` + testHy + `,` + testReality + `,{"protocol":"freedom","tag":"direct"}],"routing":{"balancers":[{"selector":["pool-"],"strategy":{"type":"leastPing"}}]}}`},
		{Name: "Один", FullConfig: `{"outbounds":[` + testHy + `],"inbounds":[{"listen":"0.0.0.0"}]}`},
		{Name: "Два", FullConfig: `{"outbounds":[` + testXHTTP + `]}`},
	}
	list, err := desktopCatalog(rows)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestGatewayCatalog(t *testing.T) {
	list := sampleCatalog(t)
	if len(list) != 4 || list[0].protocol() != "leastPing" || list[1].Name != "Один" || list[1].protocol() != "hysteria2" || list[2].protocol() != "vless" || list[3].Name != "Группа · #2" {
		t.Fatal("missing group member or duplicate profile")
	}
	data, _ := json.Marshal(list)
	for _, bad := range []string{"0.0.0.0", "inbounds", "freedom", "pool-", "routing"} {
		if strings.Contains(string(data), bad) {
			t.Fatal("unexpected Desktop fields")
		}
	}
}

func TestGatewayRejectsUnsupported(t *testing.T) {
	for _, raw := range []string{
		strings.Replace(testHy, `"tlsSettings":{`, `"tlsSettings":{"allowInsecure":true,`, 1),
		strings.Replace(testHy, `"fake-auth"`, `""`, 1),
		strings.Replace(testReality, `"realitySettings":{`, `"realitySettings":{"show":true,`, 1),
		strings.Replace(testXHTTP, `"path":`, `"downloadSettings":`, 1),
		`{"tag":"direct","protocol":"freedom"}`, testXHTTP + `,` + testHy,
	} {
		list, err := desktopCatalog([]incydb.Server{{Name: "Test", FullConfig: `{"outbounds":[` + raw + `]}`}})
		if list != nil || err == nil || strings.Contains(err.Error(), "fake-auth") {
			t.Fatal("invalid outbound accepted or echoed")
		}
	}
}
