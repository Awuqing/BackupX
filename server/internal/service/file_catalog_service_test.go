package service

import (
	"errors"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
)

const catalogSource = `{"type":"file","sourcePaths":["/srv/site"]}`
const catalogFiles = `{"entries":[{"p":"site/keep","s":4},{"p":"site/gone","s":3},{"p":"site/edit","s":2}]}`

func seedFilePoint(t *testing.T, s *BackupRecordService, record model.BackupRecord) uint {
	t.Helper()
	record.StoragePath = "object"
	record.StorageTargetID = 1
	if record.TaskID == 0 {
		record.TaskID = 1
	}
	if record.Status == "" {
		record.Status = "success"
	}
	if err := s.records.Create(t.Context(), &record); err != nil {
		t.Fatal(err)
	}
	return record.ID
}

func requireFileError(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestFilePointsAndDifferentialBrowsing(t *testing.T) {
	_, s, _, _, _, _, _ := newExecutionTestServices(t)
	ctx := t.Context()
	base := seedFilePoint(t, s, model.BackupRecord{Manifest: catalogFiles, SourceSnapshot: catalogSource})
	diff := seedFilePoint(t, s, model.BackupRecord{BackupKind: "differential", BaseRecordID: base, SourceSnapshot: catalogSource,
		Manifest: `{"changed":[{"p":"site/new","s":5},{"p":"site/edit","s":20}],"deleted":["site/gone"]}`})
	points, err := s.FilePoints(ctx, 1, 0, 1)
	if err != nil || len(points.Items) != 1 || points.Items[0].ID != diff || points.NextBeforeID != diff {
		t.Fatalf("latest: %+v, %v", points, err)
	}
	points, err = s.FilePoints(ctx, 1, points.NextBeforeID, 1)
	if err != nil || points.Items[0].ID != base || points.NextBeforeID != 0 {
		t.Fatalf("previous: %+v, %v", points, err)
	}
	got, err := s.BrowseFiles(ctx, diff, BrowseFilesInput{TaskID: 1})
	if err != nil || got.Total != 1 || got.Entries[0].Size != 29 || !got.NodeLocal || got.Point.BaseRecordID != base || got.SourcePaths[0] != "/srv/site" {
		t.Fatalf("root: %+v, %v", got, err)
	}
	got, err = s.BrowseFiles(ctx, diff, BrowseFilesInput{TaskID: 1, CompareID: base, CatalogQuery: backup.CatalogQuery{Directory: "site", Change: "removed"}})
	if err != nil || got.Compare.ID != base || got.Total != 1 || got.Entries[0].Path != "site/gone" || got.Changes.Modified != 1 || got.Changes.Added != 1 {
		t.Fatalf("compare: %+v, %v", got, err)
	}
	_, err = s.BrowseFiles(ctx, diff, BrowseFilesInput{TaskID: 1, CatalogQuery: backup.CatalogQuery{Directory: "site/gone"}})
	requireFileError(t, err, "FILE_DIRECTORY_NOT_FOUND")
}

func TestFileBrowserRejectsUnknownPointsAndIncompatibleSources(t *testing.T) {
	_, s, _, _, _, _, _ := newExecutionTestServices(t)
	base := seedFilePoint(t, s, model.BackupRecord{Manifest: catalogFiles, SourceSnapshot: catalogSource})
	for _, tc := range []struct {
		record model.BackupRecord
		code   string
	}{
		{model.BackupRecord{TaskID: 2, SourceSnapshot: catalogSource, Manifest: catalogFiles}, "FILE_POINT_NOT_FOUND"},
		{model.BackupRecord{NodeID: 2, SourceSnapshot: catalogSource, Manifest: catalogFiles}, "FILE_POINT_MISMATCH"},
		{model.BackupRecord{SourceSnapshot: `{"type":"file","sourcePaths":["/other/site"]}`, Manifest: catalogFiles}, "FILE_POINT_MISMATCH"},
		{model.BackupRecord{Manifest: catalogFiles}, "FILE_POINT_MISMATCH"},
		{model.BackupRecord{Status: "failed", SourceSnapshot: catalogSource, Manifest: catalogFiles}, "FILE_POINT_UNAVAILABLE"},
		{model.BackupRecord{SourceSnapshot: `{"type":"mysql"}`, Manifest: catalogFiles}, "FILE_POINT_UNAVAILABLE"},
		{model.BackupRecord{BackupKind: "differential", SourceSnapshot: catalogSource, BaseRecordID: base}, "FILE_MANIFEST_MISSING"},
		{model.BackupRecord{BackupKind: "differential", SourceSnapshot: catalogSource, BaseRecordID: 99, Manifest: `{"changed":[]}`}, "BACKUP_CONTENTS_CHAIN_INVALID"},
		{model.BackupRecord{SourceSnapshot: catalogSource, Manifest: "{}"}, "FILE_MANIFEST_INVALID"},
	} {
		id := seedFilePoint(t, s, tc.record)
		_, err := s.BrowseFiles(t.Context(), base, BrowseFilesInput{TaskID: 1, CompareID: id})
		requireFileError(t, err, tc.code)
	}
	_, err := s.BrowseFiles(t.Context(), 99, BrowseFilesInput{TaskID: 1})
	requireFileError(t, err, "FILE_POINT_NOT_FOUND")
	_, err = s.BrowseFiles(t.Context(), base, BrowseFilesInput{TaskID: 1, CompareID: base})
	requireFileError(t, err, "FILE_QUERY_INVALID")
}
