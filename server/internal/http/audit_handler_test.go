package http

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"net/http/httptest"
	"testing"

	"backupx/server/internal/model"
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

func TestAuditCSVPreservesTextAndReportsWriteFailures(t *testing.T) {
	items := []model.AuditLog{{ID: 17, Username: "  =1+2", TargetID: "-7", TargetName: "\ufeff+1", Detail: "@example, 换行\n第二行", ClientIP: "2001:db8::1"}}
	var out bytes.Buffer
	if err := writeAuditCSV(&out, items); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 2 || len(rows[1]) != 10 {
		t.Fatalf("unexpected output: %v, %v", rows, err)
	}
	row := rows[1]
	if row[1] != "'  =1+2" || row[5] != "'-7" || row[6] != "'\ufeff+1" || row[7] != "'@example, 换行\n第二行" || row[8] != "2001:db8::1" || row[9] != "17" {
		t.Fatalf("unexpected CSV row: %q", row)
	}
	reader, writer := io.Pipe()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeAuditCSV(writer, items); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("lost write error: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}
