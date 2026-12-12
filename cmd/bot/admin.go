package main

import (
	"errors"
	"strconv"
	"strings"
)

func parseAdminIDs(raw string) (map[int64]struct{}, error) {
	ids := make(map[int64]struct{})
	if strings.TrimSpace(raw) == "" {
		return ids, nil
	}
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("TELEGRAM_ADMIN_IDS must contain comma-separated positive Telegram user IDs")
		}
		ids[id] = struct{}{}
	}
	return ids, nil
}
