package main

import "testing"

func TestParseAdminIDs(t *testing.T) {
	for _, raw := range []string{"", "  "} {
		if ids, err := parseAdminIDs(raw); err != nil || len(ids) != 0 {
			t.Fatal(ids, err)
		}
	}
	ids, err := parseAdminIDs(" 42, 5000000000,42 ")
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	for _, id := range []int64{42, 5000000000} {
		if _, ok := ids[id]; !ok {
			t.Fatal(id)
		}
	}
	for _, raw := range []string{"0", "-1", "1,abc", "2,,3", "1,", "12345678901234567890123"} {
		if _, err := parseAdminIDs(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
