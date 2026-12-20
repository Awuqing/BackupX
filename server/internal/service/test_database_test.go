package service

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// closeTestDatabase releases SQLite file handles before testing.TempDir cleanup.
// Windows does not permit removal of an open database file.
func closeTestDatabase(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get test database handle: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
}

// 服务测试只共享迁移完成并已关闭的空库字节，每个测试保留独立文件、事务和连接池。
// Windows 上为每个用例重复同步全部建表和索引操作曾耗尽整个测试包的超时。
var serviceTestSchema struct {
	once sync.Once
	data []byte
	err  error
}

func buildServiceTestSchema(path string) ([]byte, error) {
	db, err := database.Open(config.DatabaseConfig{Path: path}, nil)
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if err := sqlDB.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func newServiceTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	dir := t.TempDir()
	serviceTestSchema.once.Do(func() {
		serviceTestSchema.data, serviceTestSchema.err = buildServiceTestSchema(filepath.Join(dir, "schema.db"))
	})
	if serviceTestSchema.err != nil {
		t.Fatalf("prepare service test schema: %v", serviceTestSchema.err)
	}
	path := filepath.Join(dir, "backupx.db")
	if err := os.WriteFile(path, serviceTestSchema.data, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.Open(path+"?_pragma=busy_timeout(5000)"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	closeTestDatabase(t, db)
	return db
}

func TestServiceDatabasesAreIsolated(t *testing.T) {
	first := newServiceTestDatabase(t)
	if err := first.Exec("INSERT INTO system_configs (key, value) VALUES (?, ?)", "scope", "first").Error; err != nil {
		t.Fatal(err)
	}
	second := newServiceTestDatabase(t)
	var count int64
	if err := second.Raw("SELECT count(*) FROM system_configs WHERE key = ?", "scope").Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("shared test data: count=%d, err=%v", count, err)
	}
}
