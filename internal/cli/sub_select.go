package cli

import (
	"fmt"
	"strconv"
	"strings"

	"incy-cli/internal/incydb"
)

func selectSubscriptions(subsList []incydb.Subscription, selector string) ([]incydb.Subscription, error) {
	if len(subsList) == 0 {
		return nil, fmt.Errorf("подписки не найдены")
	}
	q := strings.TrimSpace(selector)
	if q == "" || strings.EqualFold(q, "all") {
		var out []incydb.Subscription
		for _, s := range subsList {
			if s.IsEnabled {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("нет включённых подписок; укажи номер или имя")
		}
		return out, nil
	}
	number := strings.HasPrefix(q, "#")
	q = strings.TrimPrefix(q, "#")
	if n, err := strconv.Atoi(q); err == nil && (number || len(q) < 8) {
		if n < 1 || n > len(subsList) {
			return nil, fmt.Errorf("нет подписки #%d (доступно 1–%d)", n, len(subsList))
		}
		return []incydb.Subscription{subsList[n-1]}, nil
	}
	if number {
		return nil, fmt.Errorf("после # укажи номер подписки")
	}
	lq := strings.ToLower(q)
	// Exact id first, then a unique long prefix.
	for _, s := range subsList {
		if s.ID == q {
			return []incydb.Subscription{s}, nil
		}
	}
	if len(q) >= 8 {
		var matched []incydb.Subscription
		for _, s := range subsList {
			if strings.HasPrefix(strings.ToLower(s.ID), lq) {
				matched = append(matched, s)
			}
		}
		if len(matched) == 1 {
			return matched, nil
		}
		if len(matched) > 1 {
			return nil, fmt.Errorf("несколько подписок подходят под ID: %s; укажи номер", formatSubCandidates(matched))
		}
	}
	var exact, candidates []incydb.Subscription
	for _, s := range subsList {
		if strings.EqualFold(s.Name, q) {
			exact = append(exact, s)
		} else if strings.Contains(strings.ToLower(s.Name), lq) {
			candidates = append(candidates, s)
		}
	}
	if len(exact) > 0 {
		candidates = exact
	}
	switch len(candidates) {
	case 0:
		return nil, fmt.Errorf("подписка не найдена")
	case 1:
		return candidates, nil
	default:
		return nil, fmt.Errorf("найдено несколько подписок: %s; укажи номер", formatSubCandidates(candidates))
	}
}

func formatSubCandidates(list []incydb.Subscription) string {
	parts := make([]string, 0, len(list))
	for _, s := range list {
		id := s.ID
		if len(id) > 8 {
			id = id[:8]
		}
		parts = append(parts, fmt.Sprintf("«%s» (%s)", subLabel(s.Name), id))
	}
	return strings.Join(parts, ", ")
}
