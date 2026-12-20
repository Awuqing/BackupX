package repository

import (
	"sync"
	"testing"
)

func TestBackupRecordAccess(t *testing.T) {
	var access recordAccess
	first, second := access.TryUse(1), access.TryUse(1)
	if first == nil || second == nil || access.TryRemove(1) != nil {
		t.Fatal("readers must exclude only removal")
	}
	first()
	first()
	if access.TryRemove(1) != nil {
		t.Fatal("duplicate release affected second user")
	}
	second()
	release := access.TryRemove(1)
	if release == nil {
		t.Fatal("expected exclusive access")
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if access.TryRemove(1) != nil || access.TryUse(1) != nil {
				t.Error("claimed record during removal")
			}
			if unlock := access.TryRemove(uint(2 + i)); unlock != nil {
				unlock()
			} else {
				t.Error("independent record blocked")
			}
		})
	}
	wg.Wait()
	release()
	third := access.TryUse(1)
	if third == nil || access.TryRemove(1) != nil {
		t.Fatal("failed to reuse record")
	}
	release()
	third()
	if len(access.users) != 0 {
		t.Fatal("inactive record leaked")
	}
}
