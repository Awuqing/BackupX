package repository

import "sync"

// recordAccess 只协调同一 Master 进程内的短暂竞争，任务和备份记录使用各自的实例。
// 使用方先占用再写入运行记录，删除方先独占再查依赖，并持有至存储和数据库操作都结束。
// 不在网络 I/O 期间占有互斥锁或开启数据库事务。记录不再被使用时立即释放条目。
type recordAccess struct {
	mu    sync.Mutex
	users map[uint]int
}

// TryUse 允许同时读取或创建多个操作。nil 表示删除已开始。
func (a *recordAccess) TryUse(id uint) func() {
	return a.acquire(id, false)
}

// TryRemove 对单条记录独占。nil 表示正在使用或删除，调用方应跳过清理。
func (a *recordAccess) TryRemove(id uint) func() {
	return a.acquire(id, true)
}

func (a *recordAccess) acquire(id uint, removing bool) func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	count := a.users[id]
	if count < 0 || (removing && count > 0) {
		return nil
	}
	if a.users == nil {
		a.users = make(map[uint]int)
	}
	if removing {
		a.users[id] = -1
	} else {
		a.users[id]++
	}
	return sync.OnceFunc(func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.users[id] > 1 {
			a.users[id]--
		} else {
			delete(a.users, id)
		}
	})
}
