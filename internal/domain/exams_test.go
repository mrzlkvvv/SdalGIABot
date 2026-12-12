package domain

import (
	"testing"
	"time"
)

func TestSubscriptionExpiry(t *testing.T) {
	tests := []struct{ created, expires string }{
		{"2024-02-29T01:02:03.456Z", "2025-02-28T01:02:03.456Z"},
		{"2024-03-01T01:02:03+07:00", "2025-02-28T18:02:03Z"},
		{"2024-03-01T01:02:03Z", "2025-03-01T01:02:03Z"},
	}
	for _, tt := range tests {
		t.Run(tt.created, func(t *testing.T) {
			created, err := time.Parse(time.RFC3339Nano, tt.created)
			if err != nil {
				t.Fatal(err)
			}
			if got := SubscriptionExpiry(created).Format(time.RFC3339Nano); got != tt.expires {
				t.Fatalf("expiry = %s, want %s", got, tt.expires)
			}
		})
	}
}
