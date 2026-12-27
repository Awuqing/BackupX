package service

import (
	"context"
	"errors"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func TestFileHistoryDistinguishesMissingUnknownAndDifferentSource(t *testing.T) {
	_, s, _, _, _, _, _ := newExecutionTestServices(t)
	ctx := t.Context()
	base := seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource, Manifest: catalogFiles})
	seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource, BackupKind: "differential", BaseRecordID: base,
		Manifest: `{"changed":[],"deleted":["site/gone"]}`})
	seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource, BackupKind: "differential", BaseRecordID: base})
	seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource, Manifest: "truncated"})
	seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: `{"type":"file","sourcePaths":["/old/site"]}`, Manifest: catalogFiles})
	history, err := s.FileHistory(ctx, FileHistoryInput{TaskID: 1, AnchorID: base, Path: "site/gone"})
	if err != nil || len(history.Items) != 5 {
		t.Fatalf("history: %+v, %v", history, err)
	}
	for i, status := range []string{"differentSource", "unavailable", "unavailable", "absent", "present"} {
		if history.Items[i].Status != status {
			t.Errorf("item %d: %+v", i, history.Items[i])
		}
	}
	if got := history.Items[4].Matches[0]; got.Path != "site/gone" || got.Size != 3 {
		t.Fatalf("match: %+v", got)
	}
	search, err := s.FileHistory(ctx, FileHistoryInput{TaskID: 1, Keyword: "GONE"})
	if err != nil || search.Items[0].Total != 1 || search.Items[0].SourcePaths[0] != "/old/site" || search.Items[3].Total != 0 || search.Items[4].Total != 1 {
		t.Fatalf("search: %+v, %v", search, err)
	}
}

func TestFileHistoryBoundsWorkAndChecksInput(t *testing.T) {
	_, s, _, _, _, _, _ := newExecutionTestServices(t)
	for i := 0; i < 10; i++ {
		seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource, Manifest: catalogFiles})
	}
	q := FileHistoryInput{TaskID: 1, Keyword: "site"}
	history, err := s.FileHistory(t.Context(), q)
	if err != nil || len(history.Items) != 8 || history.Items[0].Total != 4 || len(history.Items[0].Matches) != 3 {
		t.Fatalf("first: %+v, %v", history, err)
	}
	q.BeforeID = history.NextBeforeID
	history, err = s.FileHistory(t.Context(), q)
	if err != nil || len(history.Items) != 2 || history.NextBeforeID != 0 || history.Items[0].Point.ID >= q.BeforeID {
		t.Fatalf("second: %+v, %v", history, err)
	}
	for _, input := range []FileHistoryInput{{TaskID: 1}, {TaskID: 1, Path: "a"}, {TaskID: 1, AnchorID: 1, Path: "../a"}, {TaskID: 1, AnchorID: 1, Path: "a", Keyword: "a"}} {
		_, err := s.FileHistory(t.Context(), input)
		requireFileError(t, err, "FILE_HISTORY_INVALID")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.FileHistory(ctx, q); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

type countedCatalogReads struct {
	repository.BackupRecordRepository
	reads map[uint]int
}

func (r countedCatalogReads) FindManifest(ctx context.Context, id uint) (*model.BackupRecord, error) {
	r.reads[id]++
	return r.BackupRecordRepository.FindManifest(ctx, id)
}

func TestFileHistoryReusesOnlyTheCurrentBaselinePerRequest(t *testing.T) {
	_, s, _, _, _, _, _ := newExecutionTestServices(t)
	ctx := t.Context()
	base := seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource, Manifest: catalogFiles})
	var points []uint
	for _, delta := range []string{`{"changed":[]}`, `{"changed":[],"deleted":["site/keep"]}`, `{"changed":[{"p":"site/keep","s":7}]}`, `{"changed":[]}`} {
		points = append(points, seedFilePoint(t, s, model.BackupRecord{SourceSnapshot: catalogSource,
			Manifest: delta, BackupKind: "differential", BaseRecordID: base}))
	}
	reads := make(map[uint]int)
	s.records = countedCatalogReads{s.records, reads}
	query := FileHistoryInput{TaskID: 1, AnchorID: base, Path: "site/keep"}
	for i := 1; i <= 2; i++ {
		result, err := s.FileHistory(ctx, query)
		if err != nil || len(result.Items) != 5 {
			t.Fatalf("history: %+v %v", result, err)
		}
		for j, size := range []int64{4, 7, 0, 4, 4} {
			item := result.Items[j]
			if size == 0 && item.Status != "absent" || size > 0 && (item.Status != "present" || item.Matches[0].Size != size) {
				t.Errorf("unexpected history item %d: %+v", j, item)
			}
		}
		if reads[base] != i {
			t.Fatalf("baseline reads: got %d, want %d", reads[base], i)
		}
	}
	clear(reads)
	compare, err := s.BrowseFiles(ctx, points[2], BrowseFilesInput{TaskID: 1, CompareID: points[1]})
	if err != nil || compare.Changes.Added != 1 || reads[base] != 1 {
		t.Fatalf("comparison: %+v, reads: %v, error: %v", compare, reads, err)
	}
}
