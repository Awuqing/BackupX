package model

import "testing"

func TestBackupRecordStoredObjects(t *testing.T) {
	record := BackupRecord{StorageTargetID: 2, StoragePath: "site/2", Status: BackupRecordStatusSuccess}
	objects, err := record.StoredObjects()
	if err != nil || len(objects) != 1 || objects[0].StoragePath != "site/2" {
		t.Fatalf("legacy record: %+v, %v", objects, err)
	}
	record.StorageUploadResults = `[{"storageTargetId":1,"status":"failed"},{"storageTargetId":2,"status":"success"},{"storageTargetId":2,"storagePath":"site/2","status":"success"},{"storageTargetId":4,"storagePath":"archive/2","status":"success"}]`
	objects, err = record.StoredObjects()
	if err != nil || len(objects) != 2 || objects[1].StorageTargetID != 2 || objects[0].StoragePath != "archive/2" {
		t.Fatalf("multi-target record: %+v, %v", objects, err)
	}
	for _, raw := range []string{
		"invalid", "[]", `[{"status":"success"}]`, `[{"storageTargetId":3,"status":"success"}]`,
		`[{"storageTargetId":2,"status":"success"},{"storageTargetId":2,"storagePath":"other","status":"success"}]`,
	} {
		record.StorageUploadResults = raw
		if _, err := record.StoredObjects(); err == nil {
			t.Fatalf("accepted inconsistent copy list: %s", raw)
		}
	}
	record.Status = BackupRecordStatusFailed
	record.StorageUploadResults = `[{"storageTargetId":2,"status":"failed"}]`
	if objects, err := record.StoredObjects(); err != nil || len(objects) != 0 {
		t.Fatalf("failed upload counted as an object: %+v, %v", objects, err)
	}
}
