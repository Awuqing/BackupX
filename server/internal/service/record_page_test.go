package service

import "testing"

func TestRecordPageKeepsCountsAndClampsOffset(t *testing.T) {
	count := func() (map[string]int64, error) { return map[string]int64{"success": 22, "failed": 5}, nil }
	for _, tc := range []struct {
		status string
		total  int64
		page   int
	}{
		{"success", 22, 3}, {"failed", 5, 1}, {"running", 0, 1}, {"", 27, 3},
	} {
		page, err := loadRecordPage(tc.status, 99999, 10, count, func(limit, offset int) ([]int, error) {
			if limit != 10 || offset != (tc.page-1)*limit {
				t.Fatalf("%s: limit %d offset %d", tc.status, limit, offset)
			}
			return []int{}, nil
		})
		if err != nil || page.Total != tc.total || page.Page != tc.page || page.Counts["success"] != 22 || page.Counts["failed"] != 5 {
			t.Fatalf("%s: %+v %v", tc.status, page, err)
		}
	}
}
