package http

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
)

func TestDashboardSummariesAndReadiness(t *testing.T) {
	router, auth, db := newTestHTTPRouterWithDB(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string, dst any) {
		t.Helper()
		rec := doAccountRequest(t, router, admin.Token, "GET", "/dashboard/"+path, "", 200)
		if err := json.Unmarshal(rec.Body.Bytes(), &struct{ Data any }{Data: dst}); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", fmt.Sprintf(`{"name":"local","type":"local_disk","config":{"basePath":%q}}`, t.TempDir()), 200)
	doAccountRequest(t, router, admin.Token, "POST", "/backup/tasks", `{"name":"site","type":"file","enabled":true,"slaHoursRpo":24,"sourcePath":"/source","storageTargetId":1,"cronExpr":"@daily"}`, 200)
	var sla service.SLAComplianceReport
	read("sla", &sla)
	if sla.Compliant != 1 || sla.Violated != 0 {
		t.Fatalf("first backup still within deadline: %+v", sla)
	}
	if err := db.Model(&model.BackupTask{}).Where("id = ?", 1).UpdateColumn("created_at", time.Now().UTC().Add(-48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	read("sla", &sla)
	if sla.Violated != 1 || len(sla.Violations) != 1 || !sla.Violations[0].NeverSucceeded {
		t.Fatalf("new task: %+v", sla)
	}
	now := time.Now().UTC()
	if err := db.Create(&model.Node{Name: "primary", IsLocal: true, Status: "online", LastSeen: now}).Error; err != nil {
		t.Fatal(err)
	}
	var cluster service.ClusterOverview
	read("cluster", &cluster)
	if cluster.TotalNodes != 1 || cluster.OnlineNodes != 1 || len(cluster.Nodes) != 1 || !cluster.Nodes[0].IsLocal {
		t.Fatalf("cluster: %+v", cluster)
	}
	for i, status := range []string{"success", "failed", "failed"} {
		completed := now.Add(-time.Duration(i*i) * 24 * time.Hour)
		record := model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: status, StartedAt: completed.Add(-time.Minute), CompletedAt: &completed}
		if i == 0 {
			record.FileSize = 123
		}
		if err := db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	var recovered service.SLAComplianceReport
	read("sla", &recovered)
	if recovered.Compliant != 1 || recovered.Violated != 0 || len(recovered.Violations) != 0 {
		t.Fatalf("SLA after success: %+v", recovered)
	}
	var stats service.DashboardStats
	read("stats", &stats)
	if stats.TotalTasks != 1 || stats.TotalRecords != 3 || stats.TotalBackupBytes != 123 || stats.EnabledTasks != 1 {
		t.Fatalf("stats: %+v", stats)
	}
	var groups service.BreakdownStats
	read("breakdown?days=3", &groups)
	if len(groups.ByType) != 1 || groups.ByType[0].Key != "file" || len(groups.ByNode) != 1 || len(groups.ByStorage) != 1 || groups.ByStorage[0].TotalSize != 123 {
		t.Fatalf("breakdown: %+v", groups)
	}
	counts := map[string]int64{}
	for _, row := range groups.ByStatus {
		counts[row.Key] = row.Count
	}
	if counts["success"] != 1 || counts["failed"] != 1 {
		t.Fatalf("unexpected window: %+v", counts)
	}
	for _, step := range []struct {
		days string
		runs int
	}{{"3", 2}, {"invalid", 3}} {
		var perf []service.NodePerformance
		read("node-performance?days="+step.days, &perf)
		if len(perf) != 1 || perf[0].TotalRuns != step.runs || perf[0].SuccessRuns != 1 || perf[0].TotalBytes != 123 {
			t.Fatalf("performance: %+v", perf)
		}
	}
	for _, suffix := range []string{"", "&calendar=true"} {
		var timeline []repository.BackupTimelinePoint
		read("timeline?days=3"+suffix, &timeline)
		var total int64
		for _, p := range timeline {
			total += p.Total
		}
		if total != 2 || (suffix != "" && len(timeline) != 3) {
			t.Fatalf("timeline: %+v", timeline)
		}
	}
	for _, query := range []string{"days=bad", "days=367&calendar=true"} {
		doAccountRequest(t, router, admin.Token, "GET", "/dashboard/timeline?"+query, "", 400)
	}
	check := func(path string, status int, want string) {
		t.Helper()
		var probe struct{ Status string }
		rec := doAccountRequest(t, router, "", "GET", path, "", status)
		if err := json.Unmarshal(rec.Body.Bytes(), &probe); err != nil || probe.Status != want {
			t.Fatalf("%s: %s", path, rec.Body)
		}
	}
	check("/ready", 200, "ready")
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	check("/health", 200, "live")
	check("/ready", 503, "not_ready")
}
