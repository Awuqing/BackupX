package http

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAuditFilterMatchesPageAndExport(t *testing.T) {
	request := func(query string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/audit-logs?"+query, nil)
		return c
	}
	options, err := parseAuditFilter(request("action=manual_run&username=ops&targetType=backup_record&targetId=4&clientIp=2001%3Adb8%3A%3A3&limit=20&offset=10&dateFrom=2026-04-01T00:00:00Z&dateTo=2026-04-01T08:00:00%2B08:00"))
	if err != nil || options.ClientIP != "2001:db8::3" || options.TargetType != "backup_record" || options.TargetID != "4" || options.Limit != 20 || options.Offset != 10 || !options.DateFrom.Equal(*options.DateTo) {
		t.Fatalf("unexpected filter: %+v %v", options, err)
	}
	for _, q := range []string{"limit=-1", "limit=10001", "offset=bad", "offset=-1", "dateTo=tomorrow", "dateFrom=2026-04-02T00:00:00Z&dateTo=2026-04-01T00:00:00Z"} {
		if _, err := parseAuditFilter(request(q)); err == nil {
			t.Fatalf("accepted invalid filter %q", q)
		}
	}
}
