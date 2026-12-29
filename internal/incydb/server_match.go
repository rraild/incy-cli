package incydb

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type existingServer struct {
	id         string
	name       string
	address    string
	port       int
	protocol   string
	uuid       string
	password   string
	createdAt  int64
	orderIndex int64
	group      bool
}

func loadExisting(tx *sql.Tx, subID string) ([]existingServer, error) {
	rows, err := tx.Query(`
		SELECT id, name, address, port, proxyProtocol,
		       COALESCE(uuid, ''), COALESCE(password, ''),
		       COALESCE(fullConfigJson, ''), COALESCE(createdAt, 0), COALESCE(orderIndex, 0)
		FROM servers WHERE subscriptionId = ? ORDER BY orderIndex ASC`, subID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []existingServer
	for rows.Next() {
		var r existingServer
		var cfg string
		if err := rows.Scan(&r.id, &r.name, &r.address, &r.port, &r.protocol,
			&r.uuid, &r.password, &cfg, &r.createdAt, &r.orderIndex); err != nil {
			return nil, err
		}
		if cfg != "" {
			var profile struct {
				Routing struct {
					Balancers []json.RawMessage
				}
			}
			if json.Unmarshal([]byte(cfg), &profile) != nil {
				return nil, fmt.Errorf("не удалось проверить конфигурацию сервера; обнови подписку в INCY Desktop")
			}
			r.group = len(profile.Routing.Balancers) > 0
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func matchExisting(old []existingServer, used []bool, in ServerInput) int {
	cred := in.UUID
	if cred == "" {
		cred = in.Password
	}
	key := strings.ToLower(in.Name) + "\x00" + strings.ToUpper(in.Protocol) + "\x00" +
		strings.ToLower(in.Address) + "\x00" + strconv.Itoa(in.Port) + "\x00" + cred
	// Pass 1: full identity.
	for i, r := range old {
		if used[i] || r.group {
			continue
		}
		rc := r.uuid
		if rc == "" {
			rc = r.password
		}
		rk := strings.ToLower(r.name) + "\x00" + strings.ToUpper(r.protocol) + "\x00" +
			strings.ToLower(r.address) + "\x00" + strconv.Itoa(r.port) + "\x00" + rc
		if rk == key {
			return i
		}
	}
	// Pass 2: same name and protocol.
	for i, r := range old {
		if !used[i] && !r.group &&
			strings.EqualFold(r.name, in.Name) && strings.EqualFold(r.protocol, in.Protocol) {
			return i
		}
	}
	// Pass 3: same display name.
	for i, r := range old {
		if !used[i] && !r.group && strings.EqualFold(r.name, in.Name) {
			return i
		}
	}
	return -1
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
