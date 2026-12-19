package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

// 请求已取消且后台调度器拒收时，已创建的记录必须收尾，避免长期占用备份。
func TestShutdownReleasesUnstartedOperations(t *testing.T) {
	for _, kind := range []string{"backup", "restore", "verify", "replication"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stop := func(func(context.Context)) bool {
				cancel()
				return false
			}
			source := func(s *BackupExecutionService) uint {
				record, err := s.RunTaskByIDSync(ctx, 1)
				if err != nil || record == nil || record.Status != "success" {
					t.Fatalf("source: %+v %v", record, err)
				}
				return record.ID
			}
			var startErr, listErr error
			var status string
			switch kind {
			case "backup":
				s, _, _, _, records, _, _ := newExecutionTestServices(t)
				s.async = stop
				_, startErr = s.RunTaskByID(ctx, 1)
				rows, err := records.List(t.Context(), repository.BackupRecordListOptions{})
				listErr = err
				if len(rows) == 1 {
					status = rows[0].Status
				}
			case "restore":
				h := newRestoreTestHarness(t, false)
				h.service.async = stop
				_, startErr = h.service.Start(ctx, source(h.execution), "test")
				rows, err := h.service.List(t.Context(), RestoreRecordListInput{})
				listErr = err
				if len(rows) == 1 {
					status = rows[0].Status
				}
			case "verify":
				h := newVerifyTestHarness(t)
				h.verify.async = stop
				_, startErr = h.verify.Start(ctx, source(h.execution), model.VerificationModeQuick, "test")
				rows, err := h.verify.List(t.Context(), VerificationRecordListInput{})
				listErr = err
				if len(rows) == 1 {
					status = rows[0].Status
				}
			case "replication":
				h := newReplicationTestHarness(t)
				h.repl.async = stop
				_, startErr = h.repl.Start(ctx, source(h.execution), 2, "test")
				rows, err := h.repl.List(t.Context(), ReplicationRecordListInput{})
				listErr = err
				if len(rows) == 1 {
					status = rows[0].Status
				}
			}
			var problem *apperror.AppError
			if !errors.As(startErr, &problem) || problem.Status != http.StatusServiceUnavailable || listErr != nil || status != "failed" {
				t.Fatalf("start: %v, list: %v, status: %q", startErr, listErr, status)
			}
		})
	}
}
