package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type brokenSearchTargets struct {
	repository.StorageTargetRepository
}

func (brokenSearchTargets) List(context.Context) ([]model.StorageTarget, error) {
	return nil, errors.New("target store is not ready")
}

func TestSearchLinksAndPartialFailures(t *testing.T) {
	ctx := context.Background()
	_, _, tasks, targets, records, _, _ := newExecutionTestServices(t)
	nodes := &nodeRepoStub{nodes: []model.Node{{ID: 8, Name: "edge", Labels: "SITE,db"}}}
	search := NewSearchService(tasks, records, targets, nodes)
	record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: time.Now().UTC(), Status: "failed"}
	if err := records.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	result, err := search.Search(ctx, " sItE ")
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalCount != 3 || len(result.Tasks) != 1 || result.Tasks[0].URL != "/backup/tasks?taskId=1" ||
		len(result.Nodes) != 1 || result.Nodes[0].URL != "/nodes?nodeId=8" ||
		len(result.Records) != 1 || result.Records[0].URL != "/backup/records?recordId=1" || result.Records[0].Title != "#1" {
		t.Fatalf("missing result links: %+v", result)
	}
	storageResult, err := search.Search(ctx, "local")
	if err != nil || len(storageResult.Storage) != 1 || storageResult.Storage[0].URL != "/storage-targets?storageTargetId=1" {
		t.Fatalf("search storage: %+v %v", storageResult, err)
	}
	search.targets = brokenSearchTargets{}
	partial, err := search.Search(ctx, "site")
	if err != nil || partial.TotalCount != 3 || len(partial.Unavailable) != 1 || partial.Unavailable[0] != "storage" {
		t.Fatalf("partial query: %+v %v", partial, err)
	}
	empty, err := search.Search(ctx, " ")
	if err != nil || empty.TotalCount != 0 || len(empty.Unavailable) > 0 {
		t.Fatalf("empty query: %+v %v", empty, err)
	}
}

func TestSearchRecordByIDBeyondRecentHistory(t *testing.T) {
	ctx := context.Background()
	_, _, tasks, targets, records, _, _ := newExecutionTestServices(t)
	search := NewSearchService(tasks, records, targets, nil)
	now := time.Now().UTC()
	for i := 0; i < 103; i++ {
		name := "new"
		if i == 1 {
			name = "legacy.tar"
		}
		record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: now.Add(time.Duration(i) * time.Minute), FileName: name, Status: "success"}
		if err := records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	recent, err := search.Search(ctx, "legacy")
	if err != nil || recent.TotalCount != 0 {
		t.Fatalf("recent query returned old records: %+v %v", recent, err)
	}
	exact, err := search.Search(ctx, " #2 ")
	if err != nil || exact.TotalCount != 1 || len(exact.Records) != 1 || exact.Records[0].Title != "legacy.tar" || exact.Records[0].URL != "/backup/records?recordId=2" {
		t.Fatalf("record ID search: %+v %v", exact, err)
	}
	many, err := search.Search(ctx, "new")
	if err != nil || len(many.Records) != 10 || many.Records[0].ID != 103 {
		t.Fatalf("limit: %+v %v", many, err)
	}
}
