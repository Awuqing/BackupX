package service

import (
	"maps"
	"strings"
	"testing"

	"backupx/server/internal/model"
)

func TestRestoreCoverageRequiresOneVerifiableObjectPerChainMember(t *testing.T) {
	full := model.BackupRecord{ID: 21, TaskID: 1, StorageTargetID: 5, Status: "success", StoragePath: "full", BackupKind: "full", FileSize: 12, Checksum: strings.Repeat("a", 64),
		StorageUploadResults: `[{"storageTargetId":7,"status":"success","storagePath":"full","fileSize":12},{"storageTargetId":10,"status":"failed","storagePath":"full","fileSize":12},{"storageTargetId":11,"status":"success","storagePath":"other","fileSize":12}]`}
	diff := model.BackupRecord{ID: 22, TaskID: 1, StorageTargetID: 5, Status: "success", StoragePath: "diff", BackupKind: "differential", BaseRecordID: 21, FileSize: 14, Checksum: strings.Repeat("b", 64)}
	copy := model.ReplicationRecord{BackupRecordID: 22, TaskID: 1, SourceTargetID: 5, DestTargetID: 7, Status: "success", StoragePath: "diff", FileSize: 14, Checksum: strings.ToUpper(diff.Checksum)}
	partial := copy
	partial.DestTargetID = 8
	chain := []model.BackupRecord{full, diff}
	coverage, err := restoreCoverage(chain, []model.ReplicationRecord{copy, copy, partial, partial})
	if err != nil || !maps.Equal(coverage, map[uint]int{7: 2, 8: 1}) {
		t.Fatalf("coverage %v %v", coverage, err)
	}
	for _, change := range []func(*model.ReplicationRecord){
		func(r *model.ReplicationRecord) { r.TaskID++ }, func(r *model.ReplicationRecord) { r.BackupRecordID++ },
		func(r *model.ReplicationRecord) { r.SourceTargetID++ }, func(r *model.ReplicationRecord) { r.Status = "running" },
		func(r *model.ReplicationRecord) { r.StoragePath = "wrong" }, func(r *model.ReplicationRecord) { r.FileSize++ },
		func(r *model.ReplicationRecord) { r.Checksum = full.Checksum },
	} {
		wrong := copy
		change(&wrong)
		got, err := restoreCoverage(chain, []model.ReplicationRecord{wrong})
		if err != nil || !maps.Equal(got, map[uint]int{7: 1}) {
			t.Fatalf("unrelated replica selected: %v %v", got, err)
		}
	}
	diff.StorageTargetID = 7
	if got, err := restoreCoverage([]model.BackupRecord{full, diff}, nil); err != nil || got[7] != 2 {
		t.Errorf("changed primary: %v %v", got, err)
	}
	for _, change := range []func(*model.BackupRecord){
		func(r *model.BackupRecord) { r.Checksum = "" }, func(r *model.BackupRecord) { r.Checksum = strings.Repeat("z", 64) },
		func(r *model.BackupRecord) { r.BackupKind = "repository" }, func(r *model.BackupRecord) { r.StoragePath = "../wrong" },
	} {
		wrong := full
		change(&wrong)
		if got, err := restoreCoverage([]model.BackupRecord{wrong, diff}, nil); err != nil || len(got) > 0 {
			t.Fatalf("unverifiable archive: %v %v", got, err)
		}
	}
}
