package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage/codec"
)

type backupTaskSchedulerStub struct {
	triggers    map[uint]TaskTriggers
	removeErr   error
	syncErr     error
	removedIDs  []uint
	syncedTasks []model.BackupTask
	syncedKinds []string
}

func (s *backupTaskSchedulerStub) NextTriggers() map[uint]TaskTriggers {
	return s.triggers
}

func (s *backupTaskSchedulerStub) SyncTask(_ context.Context, task *model.BackupTask) error {
	if task != nil {
		s.syncedTasks = append(s.syncedTasks, *task)
	}
	return s.syncErr
}

func (s *backupTaskSchedulerStub) PrepareTaskRule(task *model.BackupTask, kind string) (func(), error) {
	if s.syncErr != nil {
		return nil, s.syncErr
	}
	return func() {
		s.syncedTasks = append(s.syncedTasks, *task)
		s.syncedKinds = append(s.syncedKinds, kind)
	}, nil
}

func (s *backupTaskSchedulerStub) RemoveTask(_ context.Context, taskID uint) error {
	s.removedIDs = append(s.removedIDs, taskID)
	return s.removeErr
}

type failingDeleteBackupTaskRepository struct {
	repository.BackupTaskRepository
	deleteErr error
}

func (r *failingDeleteBackupTaskRepository) Delete(context.Context, uint) error {
	return r.deleteErr
}

func newBackupTaskServiceForTest(t *testing.T, fixtures ...*model.Node) (*BackupTaskService, repository.StorageTargetRepository, repository.BackupTaskRepository) {
	t.Helper()
	db := newServiceTestDatabase(t)
	targets := repository.NewStorageTargetRepository(db)
	tasks := repository.NewBackupTaskRepository(db)
	service := NewBackupTaskService(tasks, targets, codec.NewConfigCipher("task-service-secret"))
	nodes := repository.NewNodeRepository(db)
	if err := nodes.BatchCreate(t.Context(), fixtures); err != nil {
		t.Fatal(err)
	}
	service.SetNodeRepository(nodes)
	return service, targets, tasks
}

func TestBackupTaskServiceAcceptsEncryptedRemoteTasks(t *testing.T) {
	ctx := context.Background()
	service, targets, _ := newBackupTaskServiceForTest(t,
		&model.Node{ID: 41, Name: "master", Token: "master-token", Status: model.NodeStatusOnline, IsLocal: true},
		&model.Node{ID: 42, Name: "edge", Token: "edge-token", Status: model.NodeStatusOnline},
	)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("seed storage target error: %v", err)
	}

	_, err := service.Create(ctx, BackupTaskUpsertInput{
		Name:            "encrypted-node-pool",
		Type:            "file",
		Enabled:         true,
		SourcePath:      "/srv/site",
		StorageTargetID: 1,
		NodePoolTag:     "db",
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
		Encrypt:         true,
	})
	if err != nil {
		t.Fatalf("expected encrypted node-pool task to be accepted, got %v", err)
	}

	created, err := service.Create(ctx, BackupTaskUpsertInput{
		Name:            "local-encrypted",
		Type:            "file",
		Enabled:         true,
		SourcePath:      "/srv/site",
		StorageTargetID: 1,
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
		Encrypt:         true,
	})
	if err != nil {
		t.Fatalf("Create local encrypted task returned error: %v", err)
	}
	localNodeTask, err := service.Create(ctx, BackupTaskUpsertInput{
		Name:            "local-node-encrypted",
		Type:            "file",
		Enabled:         true,
		SourcePath:      "/srv/site",
		StorageTargetID: 1,
		NodeID:          41,
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
		Encrypt:         true,
	})
	if err != nil {
		t.Fatalf("Create encrypted task pinned to local node returned error: %v", err)
	}
	if localNodeTask.NodeID != 41 || !localNodeTask.Encrypt {
		t.Fatalf("expected encrypted task to keep local node, got %#v", localNodeTask)
	}
	_, err = service.Update(ctx, created.ID, BackupTaskUpsertInput{
		Name:            created.Name,
		Type:            created.Type,
		Enabled:         true,
		SourcePath:      "/srv/site",
		StorageTargetID: 1,
		NodeID:          42,
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
		Encrypt:         true,
	})
	if err != nil {
		t.Fatalf("expected encrypted fixed-node update to be accepted, got %v", err)
	}
}

func TestBackupTaskServiceValidatesReplicaDestinations(t *testing.T) {
	ctx := context.Background()
	service, targets, _ := newBackupTaskServiceForTest(t)
	for _, name := range []string{"primary", "secondary", "offline", "replica"} {
		if err := targets.Create(ctx, &model.StorageTarget{Name: name, Type: "local_disk", Enabled: name != "offline"}); err != nil {
			t.Fatal(err)
		}
	}
	input := BackupTaskUpsertInput{Name: "copy", Type: "file", SourcePath: "/srv/site", StorageTargetIDs: []uint{1, 2}}
	for _, ids := range [][]uint{{0}, {1}, {2}, {3}, {4, 4}, {99}} {
		input.ReplicationTargetIDs = ids
		var problem *apperror.AppError
		if err := service.validateInput(ctx, nil, input); !errors.As(err, &problem) || problem.Code != "BACKUP_REPLICA_TARGET_INVALID" {
			t.Fatalf("invalid destinations %v: %v", ids, err)
		}
	}
	input.ReplicationTargetIDs = []uint{4}
	if err := service.validateInput(ctx, nil, input); err != nil {
		t.Fatalf("valid replica rejected: %v", err)
	}
	input.StorageTargetIDs = []uint{1, 1}
	if err := service.validateInput(ctx, nil, input); err == nil {
		t.Fatal("accepted repeated primary storage")
	}
}

func TestBackupTaskKeepsPrimaryTargetWhenAssociationsAreReordered(t *testing.T) {
	task := &model.BackupTask{
		StorageTargetID: 12,
		StorageTargets:  []model.StorageTarget{{ID: 2, Name: "Secondary"}, {ID: 12, Name: "Primary"}},
	}
	summary := toBackupTaskSummary(task, TaskTriggers{})
	if summary.StorageTargetID != 12 || summary.StorageTargetName != "Primary" ||
		len(summary.StorageTargetIDs) != 2 || summary.StorageTargetIDs[1] != 2 || summary.StorageTargetNames[1] != "Secondary" {
		t.Fatalf("unstable target order: %+v", summary)
	}
	if ids := collectTargetIDs(task); ids[0] != 12 || task.StorageTargets[0].ID != 2 {
		t.Fatal("execution order should prefer the primary without mutating the caller")
	}
}

func TestBackupTaskServiceCreateAndGet(t *testing.T) {
	ctx := context.Background()
	service, targets, _ := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("seed storage target error: %v", err)
	}
	created, err := service.Create(ctx, BackupTaskUpsertInput{
		Name:            "site-files",
		Type:            "file",
		Enabled:         true,
		SourcePath:      "/srv/site",
		ExcludePatterns: []string{"*.log", "node_modules"},
		StorageTargetID: 1,
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if created.Name != "site-files" || len(created.ExcludePatterns) != 2 {
		t.Fatalf("unexpected created task: %#v", created)
	}
	loaded, err := service.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if loaded.StorageTargetName != "local" {
		t.Fatalf("expected storage target name local, got %s", loaded.StorageTargetName)
	}
}

func TestBackupTaskServiceDeleteKeepsTaskWhenUnscheduleFails(t *testing.T) {
	ctx := context.Background()
	service, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(ctx, BackupTaskUpsertInput{
		Name: "unschedule-failure", Type: "file", Enabled: true, SourcePath: "/srv/data",
		StorageTargetID: 1, RetentionDays: 7, Compression: "gzip", MaxBackups: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	scheduler := &backupTaskSchedulerStub{removeErr: errors.New("remove failed")}
	service.SetScheduler(scheduler)

	if _, err := service.Delete(ctx, created.ID); err == nil {
		t.Fatal("Delete should fail when the scheduler cannot remove the task")
	} else {
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != "BACKUP_TASK_UNSCHEDULE_FAILED" {
			t.Fatalf("Delete error = %#v", err)
		}
	}
	stored, err := tasks.FindByID(ctx, created.ID)
	if err != nil || stored == nil {
		t.Fatalf("task should remain after unschedule failure: task=%#v err=%v", stored, err)
	}
	if len(scheduler.removedIDs) != 1 || len(scheduler.syncedTasks) != 1 {
		t.Fatalf("scheduler calls = remove:%v sync:%d", scheduler.removedIDs, len(scheduler.syncedTasks))
	}
}

func TestBackupTaskServiceDeleteRestoresScheduleWhenPersistenceFails(t *testing.T) {
	ctx := context.Background()
	service, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(ctx, BackupTaskUpsertInput{
		Name: "delete-failure", Type: "file", Enabled: true, SourcePath: "/srv/data",
		StorageTargetID: 1, RetentionDays: 7, Compression: "gzip", MaxBackups: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	service.tasks = &failingDeleteBackupTaskRepository{
		BackupTaskRepository: tasks,
		deleteErr:            errors.New("database delete failed"),
	}
	scheduler := &backupTaskSchedulerStub{}
	service.SetScheduler(scheduler)

	if _, err := service.Delete(ctx, created.ID); err == nil {
		t.Fatal("Delete should fail when persistence fails")
	} else {
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != "BACKUP_TASK_DELETE_FAILED" {
			t.Fatalf("Delete error = %#v", err)
		}
	}
	if len(scheduler.removedIDs) != 1 || len(scheduler.syncedTasks) != 1 || scheduler.syncedTasks[0].ID != created.ID {
		t.Fatalf("scheduler rollback calls = remove:%v sync:%#v", scheduler.removedIDs, scheduler.syncedTasks)
	}
	stored, err := tasks.FindByID(ctx, created.ID)
	if err != nil || stored == nil {
		t.Fatalf("task should remain after persistence failure: task=%#v err=%v", stored, err)
	}
}

func TestBackupTaskServiceKeepsMaskedPasswordOnUpdate(t *testing.T) {
	ctx := context.Background()
	service, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("seed storage target error: %v", err)
	}
	created, err := service.Create(ctx, BackupTaskUpsertInput{
		Name:            "mysql-prod",
		Type:            "mysql",
		Enabled:         true,
		DBHost:          "127.0.0.1",
		DBPort:          3306,
		DBUser:          "root",
		DBPassword:      "secret",
		DBName:          "app",
		StorageTargetID: 1,
		RetentionDays:   7,
		Compression:     "gzip",
		MaxBackups:      5,
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	stored, err := tasks.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	originalCiphertext := stored.DBPasswordCiphertext
	updated, err := service.Update(ctx, created.ID, BackupTaskUpsertInput{
		Name:            created.Name,
		Type:            created.Type,
		Enabled:         true,
		DBHost:          "127.0.0.1",
		DBPort:          3306,
		DBUser:          "root",
		DBPassword:      "",
		DBName:          "app_updated",
		StorageTargetID: 1,
		RetentionDays:   7,
		Compression:     "gzip",
		MaxBackups:      5,
	})
	if err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	if len(updated.MaskedFields) != 1 || updated.MaskedFields[0] != "dbPassword" {
		t.Fatalf("expected masked dbPassword field, got %#v", updated.MaskedFields)
	}
	reloaded, err := tasks.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if reloaded.DBPasswordCiphertext != originalCiphertext {
		t.Fatalf("expected ciphertext unchanged")
	}
}

func TestDatabasePasswordPlaceholderRequiresMatchingTask(t *testing.T) {
	svc, targets, _ := newBackupTaskServiceForTest(t)
	ctx := t.Context()
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "test"}); err != nil {
		t.Fatal(err)
	}
	input := BackupTaskUpsertInput{Name: "db", Type: "mysql", DBHost: "localhost", DBPort: 3306, DBUser: "backup", DBName: "app", DBPassword: " " + backupTaskMaskedValue + " ", StorageTargetID: 1}
	if _, err := svc.Create(ctx, input); err == nil {
		t.Fatal("mask cannot supply the initial password")
	}
	input.DBPassword = "fixture"
	task, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.DBPassword = backupTaskMaskedValue
	input.Type = "postgresql"
	if _, err := svc.Update(ctx, task.ID, input); err == nil {
		t.Fatal("another database type must not inherit a password")
	}
	input.Type = "file"
	input.SourcePath = "/srv/site"
	input.DBPassword = "irrelevant"
	switched, err := svc.Update(ctx, task.ID, input)
	if err != nil || len(switched.MaskedFields) != 0 {
		t.Fatalf("file task must not keep credentials: %v", err)
	}
}

func TestDatabaseTaskScopeValidation(t *testing.T) {
	input := BackupTaskUpsertInput{DBHost: "db", DBPort: 3306, DBUser: "fixture", DBPassword: "fixture"}
	for _, kind := range []string{"mysql", "postgresql", "mongodb", "saphana"} {
		input.Type = kind
		for _, name := range []string{"app,logs", "app", " , , ", strings.Repeat("名", 255), strings.Repeat("名", 256)} {
			input.DBName = name
			wantErr := name == " , , " || len([]rune(name)) > 255 || (kind == "mongodb" || kind == "saphana") && name == "app,logs"
			if err := validateTaskTypeSpecificFields(input, true); (err != nil) != wantErr {
				t.Errorf("scope %s: %v", kind, err)
			}
		}
	}
}

func TestDatabaseTaskPortValidation(t *testing.T) {
	input := BackupTaskUpsertInput{Type: "mysql", DBHost: "db", DBName: "app", DBUser: "fixture", DBPassword: "fixture"}
	for _, port := range []int{-1, 0, 1, 65535, 65536} {
		input.DBPort = port
		err := validateTaskTypeSpecificFields(input, true)
		if (err == nil) != (port >= 1 && port <= 65535) {
			t.Errorf("port %d: %v", port, err)
		}
	}
}

func TestSAPHANATaskValidation(t *testing.T) {
	input := BackupTaskUpsertInput{Type: "saphana", DBHost: "db", DBPort: 30015, DBName: "SYSTEMDB", DBUser: "operator", DBPassword: "fixture"}
	invalid := input
	invalid.DBPassword = "fixture\noption"
	if err := validateTaskTypeSpecificFields(invalid, true); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("multi-line password was accepted or exposed")
	}
	for _, extra := range []map[string]any{nil, {"backupLevel": "full", "backupChannels": 1, "maxRetries": 10}, {"backupType": "log", "maxRetries": 1}} {
		input.ExtraConfig = extra
		if err := validateTaskTypeSpecificFields(input, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, extra := range []map[string]any{{"backupChannels": 2}, {"backupChannels": 33}, {"backupChannels": 1.5}, {"maxRetries": 0}, {"backupType": "other"}} {
		input.ExtraConfig = extra
		if err := validateTaskTypeSpecificFields(input, true); err == nil {
			t.Errorf("invalid settings accepted: %v", extra)
		}
	}
}

func TestSQLServerTaskValidation(t *testing.T) {
	input := BackupTaskUpsertInput{Type: "sqlserver", DBHost: "localhost", DBPort: 1433, DBUser: "backup", DBPassword: "secret", DBName: "app", ExtraConfig: map[string]any{"instanceName": "SQLEXPRESS", "trustServerCertificate": true}}
	if err := validateTaskTypeSpecificFields(input, true); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*BackupTaskUpsertInput){
		func(in *BackupTaskUpsertInput) { in.DBHost = "192.0.2.1" },
		func(in *BackupTaskUpsertInput) { in.NodePoolTag = "any-node" },
		func(in *BackupTaskUpsertInput) { in.VerifyEnabled = true },
		func(in *BackupTaskUpsertInput) { in.DBName = "app,other" },
	} {
		invalid := input
		change(&invalid)
		if err := validateTaskTypeSpecificFields(invalid, true); err == nil {
			t.Fatalf("accepted invalid SQL Server configuration: %+v", invalid)
		}
	}
}

func TestMySQLPITRTaskValidation(t *testing.T) {
	ctx := context.Background()
	svc, targets, _ := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		db     string
		pool   string
		verify bool
		extra  map[string]any
		valid  bool
	}{
		{name: "valid", db: "*", extra: map[string]any{"mysqlPitr": true, "fullIntervalHours": float64(24)}, valid: true},
		{name: "one-db", db: "app", extra: map[string]any{"mysqlPitr": true}},
		{name: "node-pool", db: "*", pool: "db", extra: map[string]any{"mysqlPitr": true}},
		{name: "auto-verify", db: "*", verify: true, extra: map[string]any{"mysqlPitr": true}},
		{name: "invalid-toggle", db: "*", extra: map[string]any{"mysqlPitr": "true"}},
		{name: "fractional-interval", db: "*", extra: map[string]any{"mysqlPitr": true, "fullIntervalHours": 1.5}},
	}
	for _, tc := range cases {
		_, err := svc.Create(ctx, BackupTaskUpsertInput{Name: tc.name, Type: "mysql", Enabled: true, DBHost: "db", DBPort: 3306, DBUser: "backup", DBPassword: "secret", DBName: tc.db, StorageTargetID: 1, NodePoolTag: tc.pool, VerifyEnabled: tc.verify, ExtraConfig: tc.extra, Compression: "gzip"})
		if (err == nil) != tc.valid {
			t.Fatalf("%s: valid=%v err=%v", tc.name, tc.valid, err)
		}
	}
}

func TestBackupTaskSummaryVerificationSupport(t *testing.T) {
	for _, tc := range []struct {
		kind, extra string
		want        bool
	}{
		{"mysql", `{"mysqlPitr":true}`, false},
		{"mysql", `{"mysqlPitr":false}`, true},
		{"mongodb", "", false},
		{"sqlserver", "", false},
		{"pgsql", "", true},
		{"file", "", true},
		{"sqlite", "", true},
	} {
		task := &model.BackupTask{Type: tc.kind, ExtraConfig: tc.extra, Enabled: true, VerifyEnabled: true, VerifyCronExpr: "@daily"}
		summary := toBackupTaskSummary(task, TaskTriggers{Verify: time.Now()})
		if summary.VerificationSupported != tc.want || (summary.NextVerifyAt != nil) != tc.want {
			t.Errorf("%s %s: support=%t next=%v", tc.kind, tc.extra, summary.VerificationSupported, summary.NextVerifyAt)
		}
	}
}

func TestBackupTaskListNextTriggersAndMaintenanceWindow(t *testing.T) {
	ctx := context.Background()
	svc, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1}); err != nil {
		t.Fatal(err)
	}
	task := &model.BackupTask{Name: "orders", Type: "file", Enabled: true, StorageTargetID: 1, CronExpr: "0 12 * * *", MaintenanceWindows: "time=22:00-06:00", VerifyEnabled: true, VerifyCronExpr: "0 14 * * *"}
	if err := tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	list := func() BackupTaskSummary {
		t.Helper()
		items, err := svc.List(ctx)
		if err != nil || len(items) != 1 {
			t.Fatalf("list: %v, %v", items, err)
		}
		return items[0]
	}
	if got := list(); got.NextBackupAt != nil || got.NextVerifyAt != nil || got.NextBackupOutsideWindow {
		t.Fatal("schedule should be absent without a scheduler")
	}
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	times := map[uint]TaskTriggers{task.ID: {Backup: at.UTC(), Verify: at.Add(2 * time.Hour)}}
	svc.SetScheduler(&backupTaskSchedulerStub{triggers: times})
	if got := list(); got.NextBackupAt == nil || !got.NextBackupAt.Equal(at) || !got.NextBackupOutsideWindow || got.NextVerifyAt == nil || !got.NextVerifyAt.Equal(at.Add(2*time.Hour)) {
		t.Fatalf("missing trigger or maintenance warning: %#v", got)
	}
	detail, err := svc.Get(ctx, task.ID)
	if err != nil || detail.NextBackupAt == nil || !detail.NextBackupAt.Equal(at) || !detail.NextBackupOutsideWindow || detail.NextVerifyAt == nil {
		t.Fatalf("task detail and list disagree about schedule: %v", err)
	}
	toggled, err := svc.Toggle(ctx, task.ID, true)
	if err != nil || toggled.NextBackupAt == nil || !toggled.NextBackupAt.Equal(at) {
		t.Fatalf("missing trigger in toggle response: %v", err)
	}
	times[task.ID] = TaskTriggers{Backup: at.Add(12 * time.Hour)}
	if got := list(); got.NextBackupOutsideWindow || got.NextVerifyAt != nil {
		t.Fatalf("unexpected warning or verification: %#v", got)
	}
	task.Enabled = false
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if got := list(); got.NextBackupAt != nil || got.NextVerifyAt != nil {
		t.Fatal("disabled task leaked a stale schedule")
	}
}

func TestBackupTaskRechecksDisabledStorageBeforeEnabling(t *testing.T) {
	ctx := context.Background()
	s, targets, _ := newBackupTaskServiceForTest(t)
	for _, name := range []string{"primary", "replica"} {
		if err := targets.Create(ctx, &model.StorageTarget{Name: name, Type: "local_disk", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	input := BackupTaskUpsertInput{Name: "files", Type: "file", SourcePath: "/srv", StorageTargetIDs: []uint{1}, ReplicationTargetIDs: []uint{2}}
	task, err := s.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{1, 2} {
		setWriteTargetEnabled(t, targets, id, false)
		if err := s.validateInput(ctx, nil, input); err == nil {
			t.Fatalf("accepted disabled storage %d", id)
		}
		if _, err := s.Toggle(ctx, task.ID, true); err == nil {
			t.Fatalf("enabled task with disabled storage %d", id)
		}
		if paused, err := s.Toggle(ctx, task.ID, false); err != nil || paused.Enabled {
			t.Fatalf("could not pause: %v", err)
		}
		setWriteTargetEnabled(t, targets, id, true)
	}
	if active, err := s.Toggle(ctx, task.ID, true); err != nil || !active.Enabled {
		t.Fatalf("could not reactivate: %v", err)
	}
}
