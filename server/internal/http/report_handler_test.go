package http

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"

	"backupx/server/internal/repository"
	"backupx/server/internal/service"
)

func TestComplianceExportFiltersLatestBackupEvidence(t *testing.T) {
	now := time.Now().UTC()
	row := service.ComplianceTaskRow{ComplianceSnapshot: repository.ComplianceSnapshot{
		TaskID: 3, TaskName: " =1+1", Type: "file", NodePoolTag: "+Edge", LastSuccessID: 10, LastSuccessAt: &now, VerificationID: 7, VerificationStatus: "failed", VerificationMode: "deep", TotalRuns: 1,
	}, Risk: "at_risk", RiskReason: "rpo_exceeded"}
	missing := service.ComplianceTaskRow{ComplianceSnapshot: repository.ComplianceSnapshot{TaskID: 30, LastSuccessAt: &now}, Risk: "ok"}
	empty := service.ComplianceTaskRow{ComplianceSnapshot: repository.ComplianceSnapshot{TaskID: 4}, Risk: "at_risk"}
	filter := reportFilter{query: "edge", risk: "at_risk", verification: "failed"}
	if !filter.valid() || (reportFilter{risk: "other"}).valid() || (reportFilter{verification: "invalid"}).valid() {
		t.Fatal("unexpected filter validity")
	}
	if !(reportFilter{verification: "missing"}).matches(&missing) || (reportFilter{verification: "missing"}).matches(&empty) || !(reportFilter{verification: "no_backup"}).matches(&empty) || (reportFilter{query: "#3"}).matches(&missing) {
		t.Fatal("incorrect category or partial ID match")
	}
	var out bytes.Buffer
	if err := writeComplianceCSV(&out, &service.ComplianceReport{Tasks: []service.ComplianceTaskRow{row, missing, empty}}, filter); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][1] != "' =1+1" || rows[1][20] != "'+Edge" || rows[1][21] != "7" || rows[1][22] != "deep" || rows[1][23] != "failed" {
		t.Fatalf("CSV: %v, %v", rows, err)
	}
	if rows[1][11] != "" || rows[1][25] != "1" {
		t.Fatalf("in-progress only: %v", rows[1])
	}
	row.Failures = 1
	if csvSuccessRate(&row) != "0.00%" {
		t.Fatal("expected a zero rate after the first failure")
	}
	row.SuccessRate = 0.99999
	if csvSuccessRate(&row) != ">99.99%" {
		t.Fatal("lost a failure in a large sample")
	}
}
