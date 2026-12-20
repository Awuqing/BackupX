package retention

import (
	"context"

	"backupx/server/internal/model"
)

// Preview 是策略试算，不获取删除占用，不访问存储，也不承诺实际可释放的字节数。
type Preview struct {
	Total           int    `json:"total"`
	Candidates      int    `json:"candidates"`
	CandidateSize   int64  `json:"candidateSize"`
	Locked          int    `json:"locked"`
	ProtectedBases  int    `json:"protectedBases"`
	ProtectedShared int    `json:"protectedShared"`
	OldestIDs       []uint `json:"oldestIds"`
}

// policyCandidates 由试算和实际清理共享。锁定的备份不占轮转名额，需要的全量基线额外保留。
func (s *Service) policyCandidates(ctx context.Context, records []model.BackupRecord, task *model.BackupTask) ([]model.BackupRecord, Preview, error) {
	now := s.now()
	result := Preview{Total: len(records), OldestIDs: []uint{}}
	var candidates []model.BackupRecord
	if gfsEnabled(task) {
		candidates = selectGFSToDelete(records, task.KeepDaily, task.KeepWeekly, task.KeepMonthly, task.KeepYearly)
	} else {
		candidates = selectRecordsToDelete(records, task.RetentionDays, task.MaxBackups, now)
	}
	if len(candidates) == 0 {
		return nil, result, nil
	}
	shared, err := s.records.SharedArchiveTargets(ctx)
	if err != nil {
		return nil, Preview{}, err
	}
	// 先保留路径冲突的记录，再检查这些记录是否仍依赖全量基线。
	unique := candidates[:0]
	for _, record := range candidates {
		if shared[record.ID] != 0 {
			result.ProtectedShared++
			continue
		}
		unique = append(unique, record)
	}
	filtered := protectDifferentialBases(records, unique)
	result.ProtectedBases = len(unique) - len(filtered)
	result.Candidates = len(filtered)
	return filtered, result, nil
}

func (s *Service) Preview(ctx context.Context, task *model.BackupTask) (Preview, error) {
	records, err := s.records.ListSuccessfulByTask(ctx, task.ID)
	if err != nil {
		return Preview{}, err
	}
	candidates, result, err := s.policyCandidates(ctx, records, task)
	if err != nil {
		return Preview{}, err
	}
	for i := range records {
		if records[i].Locked {
			result.Locked++
		}
	}
	for i := len(candidates) - 1; i >= 0; i-- {
		result.CandidateSize += candidates[i].FileSize
		if len(result.OldestIDs) < 3 {
			result.OldestIDs = append(result.OldestIDs, candidates[i].ID)
		}
	}
	return result, nil
}
