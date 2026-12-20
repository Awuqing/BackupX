package service

import "backupx/server/internal/apperror"

type RecordPage[T any] struct {
	Items    []T              `json:"items"`
	Counts   map[string]int64 `json:"counts"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

// 各状态计数共用筛选条件，当前状态只限制列表与分页总数。
func loadRecordPage[T any](status string, page, size int,
	count func() (map[string]int64, error),
	list func(limit, offset int) ([]T, error),
) (*RecordPage[T], error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "页码必须为正整数，每页 1 至 100 条", nil)
	}
	counts, err := count()
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_LIST_FAILED", "无法统计记录", err)
	}
	var total int64
	for key, n := range counts {
		if status == "" || status == key {
			total += n
		}
	}
	// 筛选结果发生变化时回到最后一个有效页，计算偏移量前先收敛页码。
	last := max(1, (total+int64(size)-1)/int64(size))
	if int64(page) > last {
		page = int(last)
	}
	items, err := list(size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	return &RecordPage[T]{Items: items, Counts: counts, Total: total, Page: page, PageSize: size}, nil
}
