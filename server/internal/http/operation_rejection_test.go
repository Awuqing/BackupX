package http

import (
	"encoding/json"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/service"
)

func TestRejectedOperationsDoNotQueueWork(t *testing.T) {
	router, auth, db := newTestHTTPRouterWithDB(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.BackupRecord{ID: 1, TaskID: 1, StorageTargetID: 1, StartedAt: time.Now().UTC(), Status: "failed"}).Error; err != nil {
		t.Fatal(err)
	}
	const backup = "/backup/records/"
	const replicate = `{"destTargetId":2}`
	for _, test := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"POST", "/backup/tasks/1/verify", "{}", 400, "VERIFY_NO_SOURCE"},
		{"POST", backup + "1/verify", "{}", 400, "VERIFY_SOURCE_INVALID"},
		{"POST", backup + "1/replicate", replicate, 400, "REPLICATION_SOURCE_INVALID"},
		{"POST", backup + "999/verify", "{}", 404, "BACKUP_RECORD_NOT_FOUND"},
		{"POST", backup + "999/replicate", replicate, 404, "BACKUP_RECORD_NOT_FOUND"},
		{"GET", "/verify/records/999", "", 404, "VERIFY_RECORD_NOT_FOUND"},
		{"GET", "/replication/records/999", "", 404, "REPLICATION_NOT_FOUND"},
	} {
		rec := doAccountRequest(t, router, admin.Token, test.method, test.path, test.body, test.status)
		var result struct{ Code string }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code != test.code {
			t.Errorf("%s: %s", test.path, rec.Body)
		}
	}
	for _, path := range []string{"/backup/tasks/1/verify", backup + "1/verify", backup + "1/replicate"} {
		doAccountRequest(t, router, admin.Token, "POST", path, "{", 400)
	}
	for _, op := range []string{"verify", "replication", "restore"} {
		path := "/" + op + "/records/"
		doAccountRequest(t, router, admin.Token, "GET", path+"bad", "", 400)
		var empty struct{ Data []json.RawMessage }
		list := doAccountRequest(t, router, admin.Token, "GET", path[:len(path)-1], "", 200)
		if err := json.Unmarshal(list.Body.Bytes(), &empty); err != nil || len(empty.Data) != 0 {
			t.Fatalf("unexpected %s jobs: %s", op, list.Body)
		}
	}
}
