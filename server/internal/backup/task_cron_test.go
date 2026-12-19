package backup

import (
	"testing"
	"time"
)

func TestTaskCronParser(t *testing.T) {
	parser := TaskCronParser{}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for expr, duration := range map[string]time.Duration{
		"0 2 * * *":              2 * time.Hour,
		"10 0 2 * * *":           2*time.Hour + 10*time.Second,
		"@daily":                 24 * time.Hour,
		"@every 5m":              5 * time.Minute,
		"CRON_TZ=UTC 15 0 * * *": 15 * time.Minute,
	} {
		plan, err := parser.Parse(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if next := plan.Next(start); !next.Equal(start.Add(duration)) {
			t.Errorf("%s: unexpected next time %s", expr, next)
		}
	}
	for _, expr := range []string{"TZ=UTC", "CRON_TZ=", "TZ= * * * * *", "@every -5m", "@every 0s", "@every 0.01s", "65 * * * *", "0 24 * * *", "bad"} {
		if _, err := parser.Parse(expr); err == nil {
			t.Errorf("invalid cron accepted: %q", expr)
		}
	}
}
