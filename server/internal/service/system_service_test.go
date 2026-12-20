package service

import "testing"

func TestCompareReleases(t *testing.T) {
	for _, tc := range []struct {
		current, latest    string
		update, comparable bool
	}{
		{"v2.9.12", "v2.10.0", true, true},
		{"2.10", "2.9", false, true},
		{"1.0.9", "v1.0.10", true, true},
		{"v2.6.0-rc.2", "2.6.0-rc.10", true, true},
		{"v2.6.0-rc.1", "2.6.0", true, true},
		{"2.6.0+local", "v2.6.0", false, true},
		{"2.6.0", "2.6.0-rc.1", false, true},
		{"v2.6.0-19-g123abc", "v2.6.0", false, false},
		{"v2.6.0-dirty", "v2.6.0", false, false},
		{"dev", "v2.6.0", false, false},
		{"v2.6.0", "invalid", false, false},
	} {
		t.Run(tc.current+"/"+tc.latest, func(t *testing.T) {
			update, comparable := compareReleases(tc.current, tc.latest)
			if update != tc.update || comparable != tc.comparable {
				t.Fatalf("got update=%t comparable=%t, want %t %t", update, comparable, tc.update, tc.comparable)
			}
		})
	}
}
