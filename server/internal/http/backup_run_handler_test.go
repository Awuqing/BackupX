package http

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
)

func TestBatchRunResultLinksOnlyTheAcceptedTaskAndHidesInternalErrors(t *testing.T) {
	record := &service.BackupRecordDetail{BackupRecordSummary: service.BackupRecordSummary{ID: 19, TaskID: 5, TaskName: "site", Status: "running"}}
	if result := batchRunResult(5, record, nil); !result.Success || result.RecordID != 19 || result.Name != "site" || result.Unconfirmed {
		t.Fatalf("accepted: %+v", result)
	}
	cause := errors.New("internal detail")
	rejected := fmt.Errorf("start: %w", apperror.Conflict("BUSY", "busy", cause))
	if result := batchRunResult(5, nil, rejected); result.Success || result.Unconfirmed || result.Error != "busy" {
		t.Fatalf("rejected: %+v", result)
	}
	for _, err := range []error{nil, cause, apperror.Internal("FAILED", "internal detail", cause)} {
		result := batchRunResult(9, record, err)
		if result.Success || !result.Unconfirmed || result.RecordID != 0 || result.Error == "" || strings.Contains(result.Error, "internal detail") {
			t.Fatalf("unconfirmed: %+v", result)
		}
	}
}

func TestBatchTasksValidateWholeSelectionBeforeChanges(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"run", "toggle", "delete"} {
		for _, body := range []string{`{"ids":[1,0],"enabled":false}`, `{"ids":[1,1],"enabled":true}`, `{"ids":[],"enabled":true}`} {
			doAccountRequest(t, router, session.Token, "POST", "/backup/tasks/batch/"+action, body, 400)
		}
	}
	const toggle = "/backup/tasks/batch/toggle"
	for _, body := range []string{`{"ids":[1]}`, `{"ids":[1],"enabled":null}`} {
		doAccountRequest(t, router, session.Token, "POST", toggle, body, 400)
	}
	doAccountRequest(t, router, session.Token, "POST", toggle, `{"ids":[1],"enabled":false}`, 200)
}
