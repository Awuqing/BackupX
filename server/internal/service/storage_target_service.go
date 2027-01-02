package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
)

type StorageTargetUpsertInput struct {
	PasswordFormat    string         `json:"passwordFormat,omitempty" binding:"omitempty,oneof=plain rclone"`
	ExpectedUpdatedAt *time.Time     `json:"expectedUpdatedAt,omitempty"`
	Name              string         `json:"name" binding:"required,min=1,max=128"`
	Type              string         `json:"type" binding:"required,min=1"`
	Description       string         `json:"description" binding:"max=255"`
	Enabled           bool           `json:"enabled"`
	Config            map[string]any `json:"config" binding:"required"`
	// QuotaBytes 软限额（字节），0 = 不限制。
	QuotaBytes int64 `json:"quotaBytes"`
}

type StorageTargetTestInput struct {
	TargetID *uint                    `json:"targetId"`
	Payload  StorageTargetUpsertInput `json:"payload"`
}

type StorageTargetSummary struct {
	Recorded        *repository.StorageAmounts `json:"recorded,omitempty"`
	ID              uint                       `json:"id"`
	Name            string                     `json:"name"`
	Type            string                     `json:"type"`
	Description     string                     `json:"description"`
	Enabled         bool                       `json:"enabled"`
	Starred         bool                       `json:"starred"`
	ConfigVersion   int                        `json:"configVersion"`
	LastTestedAt    *time.Time                 `json:"lastTestedAt"`
	LastTestStatus  string                     `json:"lastTestStatus"`
	LastTestMessage string                     `json:"lastTestMessage"`
	QuotaBytes      int64                      `json:"quotaBytes"`
	UpdatedAt       time.Time                  `json:"updatedAt"`
}

type StorageTargetDetail struct {
	StorageTargetSummary
	OAuthFlowID  string         `json:"flowId,omitempty"`
	Config       map[string]any `json:"config"`
	MaskedFields []string       `json:"maskedFields,omitempty"`
}

type StorageTargetService struct {
	targets       repository.StorageTargetRepository
	oauthSessions repository.OAuthSessionRepository
	records       repository.BackupRecordRepository
	registry      *storage.Registry
	cipher        *codec.ConfigCipher
	background    BackgroundRunner
}

func NewStorageTargetService(
	targets repository.StorageTargetRepository,
	oauthSessions repository.OAuthSessionRepository,
	registry *storage.Registry,
	cipher *codec.ConfigCipher,
) *StorageTargetService {
	return &StorageTargetService{targets: targets, oauthSessions: oauthSessions, registry: registry, cipher: cipher}
}

func (s *StorageTargetService) SetBackupRecordRepository(records repository.BackupRecordRepository) {
	s.records = records
}

func (s *StorageTargetService) SetBackgroundRunner(runner BackgroundRunner) {
	s.background = runner
}

func (s *StorageTargetService) List(ctx context.Context) ([]StorageTargetSummary, error) {
	items, err := s.targets.List(ctx)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_LIST_FAILED", "无法获取存储目标列表", err)
	}
	result := make([]StorageTargetSummary, 0, len(items))
	for _, item := range items {
		result = append(result, toStorageTargetSummary(&item))
	}
	return result, nil
}

// ListWithUsage 只读本地记录。远端容量按需分开查询，避免按存储数重复展开历史写入结果。
func (s *StorageTargetService) ListWithUsage(ctx context.Context) ([]StorageTargetSummary, error) {
	items, err := s.List(ctx)
	if err != nil || len(items) == 0 || s.records == nil {
		return items, err
	}
	usage, err := s.records.StorageUsage(ctx)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_USAGE_FAILED", "无法统计存储目标的备份记录", err)
	}
	byID := make(map[uint]repository.StorageAmounts, len(usage))
	for _, row := range usage {
		byID[row.StorageTargetID] = row.StorageAmounts
	}
	for i := range items {
		amounts := byID[items[i].ID]
		items[i].Recorded = &amounts
	}
	return items, nil
}

func (s *StorageTargetService) Get(ctx context.Context, id uint) (*StorageTargetDetail, error) {
	item, err := s.targets.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if item == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", fmt.Errorf("storage target %d not found", id))
	}
	configMap, err := s.decryptTargetConfig(item)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_DECRYPT_FAILED", "无法解密存储目标配置", err)
	}
	sensitiveFields := s.storageSensitiveFields(item.Type, configMap)
	return &StorageTargetDetail{StorageTargetSummary: toStorageTargetSummary(item), Config: codec.MaskConfig(configMap, sensitiveFields), MaskedFields: sensitiveFields}, nil
}

func (s *StorageTargetService) Create(ctx context.Context, input StorageTargetUpsertInput) (*StorageTargetDetail, error) {
	if err := s.validateType(input.Type); err != nil {
		return nil, err
	}
	existing, err := s.targets.FindByName(ctx, strings.TrimSpace(input.Name))
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_LOOKUP_FAILED", "无法检查存储目标名称", err)
	}
	if existing != nil {
		return nil, apperror.Conflict("STORAGE_TARGET_NAME_EXISTS", "存储目标名称已存在", nil)
	}
	item, err := s.buildStorageTarget(ctx, nil, input)
	if err != nil {
		return nil, err
	}
	if err := s.targets.Create(ctx, item); err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_CREATE_FAILED", "无法创建存储目标", err)
	}
	return s.Get(ctx, item.ID)
}

func (s *StorageTargetService) Update(ctx context.Context, id uint, input StorageTargetUpsertInput) (*StorageTargetDetail, error) {
	if err := s.validateType(input.Type); err != nil {
		return nil, err
	}
	existing, err := s.targets.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if existing == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", fmt.Errorf("storage target %d not found", id))
	}
	if sameName, err := s.targets.FindByName(ctx, strings.TrimSpace(input.Name)); err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_LOOKUP_FAILED", "无法检查存储目标名称", err)
	} else if sameName != nil && sameName.ID != existing.ID {
		return nil, apperror.Conflict("STORAGE_TARGET_NAME_EXISTS", "存储目标名称已存在", nil)
	}
	item, err := s.buildStorageTarget(ctx, existing, input)
	if err != nil {
		return nil, err
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	saved, err := s.targets.UpdateIfCurrent(ctx, item, existing)
	if errors.Is(err, repository.ErrRetentionInProgress) {
		if config, ok := s.retentionSecretRenewal(existing, item); ok {
			// 连接测试在写事务外进行。提交时再次核对原始配置和更新时间。
			if probeErr := s.probeStorage(ctx, item.Type, config); probeErr != nil {
				return nil, apperror.BadRequest("STORAGE_TARGET_TEST_FAILED", "新凭据连接测试未通过，已保留原配置和清理计划", probeErr)
			}
			saved, err = s.targets.RenewRetentionSecret(ctx, item, existing)
		}
	}
	if errors.Is(err, repository.ErrRetentionInProgress) {
		return nil, apperror.Conflict("STORAGE_TARGET_REMOVING_BACKUPS", "正在清理该目标上的备份，请稍后再修改连接配置", nil)
	}
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_UPDATE_FAILED", "无法更新存储目标", err)
	}
	if !saved {
		return nil, storageTargetChanged()
	}
	return s.Get(ctx, item.ID)
}

func storageTargetChanged() error {
	return apperror.Conflict("STORAGE_TARGET_CHANGED", "存储目标已更新，请重新打开并核对最新配置", nil)
}

// 只允许有明确账号标识的对象存储更换签名密钥。比较完整配置，不能仅凭
// 连接测试成功就接受新桶、不同账号或未知的路由选项。
func (s *StorageTargetService) retentionSecretRenewal(old, next *model.StorageTarget) (map[string]any, bool) {
	switch old.Type {
	case storage.TypeS3, storage.TypeAliyunOSS, storage.TypeTencentCOS, storage.TypeQiniuKodo:
	default:
		return nil, false
	}
	before, err := s.decryptTargetConfig(old)
	if err != nil {
		return nil, false
	}
	before, err = normalizeStorageKeys(old.Type, before)
	if err != nil {
		return nil, false
	}
	after, err := s.decryptTargetConfig(next)
	if err != nil {
		return nil, false
	}
	account, _ := before["accessKeyId"].(string)
	secret, _ := after["secretAccessKey"].(string)
	if strings.TrimSpace(account) == "" || strings.TrimSpace(secret) == "" || secret == before["secretAccessKey"] {
		return nil, false
	}
	before["secretAccessKey"] = secret
	return after, reflect.DeepEqual(before, after)
}

func (s *StorageTargetService) RemovalPreview(ctx context.Context, id uint) (*repository.StorageReferences, error) {
	stats, err := s.targets.References(ctx, id)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_REF_CHECK_FAILED", "无法检查存储目标引用关系", err)
	}
	if stats == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", nil)
	}
	return stats, nil
}

func (s *StorageTargetService) Delete(ctx context.Context, id uint) error {
	return s.DeleteIfUnchanged(ctx, id, nil)
}

func (s *StorageTargetService) DeleteIfUnchanged(ctx context.Context, id uint, expected *time.Time) error {
	existing, err := s.targets.FindByID(ctx, id)
	if err != nil {
		return apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if existing == nil {
		return apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", nil)
	}
	if expected != nil && !existing.UpdatedAt.Equal(*expected) {
		return storageTargetChanged()
	}
	deleted, err := s.targets.DeleteIfUnused(ctx, id, &existing.UpdatedAt)
	if err != nil {
		return apperror.Internal("STORAGE_TARGET_DELETE_FAILED", "无法删除存储目标", err)
	}
	if deleted {
		return nil
	}
	stats, err := s.RemovalPreview(ctx, id)
	if err != nil {
		return err
	}
	if stats.CanDelete || !stats.UpdatedAt.Equal(existing.UpdatedAt) {
		return storageTargetChanged()
	}
	return apperror.Conflict("STORAGE_TARGET_IN_USE", "仍有任务、备份记录、副本或运行中的操作依赖此目标，请重新检查关联", nil)
}

func (s *StorageTargetService) ToggleStar(ctx context.Context, id uint) (*StorageTargetSummary, error) {
	if err := s.targets.ToggleStar(ctx, id); err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_UPDATE_FAILED", "无法更新存储目标收藏状态", err)
	}
	item, err := s.targets.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if item == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", fmt.Errorf("storage target %d not found", id))
	}
	summary := toStorageTargetSummary(item)
	return &summary, nil
}

func (s *StorageTargetService) TestConnection(ctx context.Context, input StorageTargetTestInput) error {
	item, configMap, err := s.storageTestConfig(ctx, input)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	testErr := s.probeStorage(ctx, item.Type, configMap)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	item.LastTestedAt = &now
	if testErr != nil {
		item.LastTestStatus = "failed"
		item.LastTestMessage = storage.TestMessage("failed", testErr.Error())
	} else {
		item.LastTestStatus = "success"
		item.LastTestMessage = "连接成功"
	}
	if item.ID != 0 {
		saved, updateErr := s.targets.SaveTestResult(ctx, item)
		if updateErr != nil {
			if testErr != nil {
				return apperror.BadRequest("STORAGE_TARGET_TEST_FAILED", item.LastTestMessage, errors.Join(testErr, fmt.Errorf("save connection test result: %w", updateErr)))
			}
			return apperror.Internal("STORAGE_TARGET_TEST_RESULT_SAVE_FAILED", "连接成功，但无法保存测试结果", updateErr)
		}
		if !saved {
			return apperror.Conflict("STORAGE_TARGET_TEST_STALE", "目标或测试状态已更新，请刷新后重试", nil)
		}
	}
	if testErr != nil {
		return apperror.BadRequest("STORAGE_TARGET_TEST_FAILED", item.LastTestMessage, testErr)
	}
	return nil
}

// StartHealthMonitor 启动后台存储目标健康扫描。
// 周期性对启用的存储目标跑 TestConnection（非阻塞），并在"从成功转失败"时派发 storage_unhealthy 事件。
// interval 建议 5m；dispatcher 为 nil 时仅更新 LastTestStatus 不告警。
func (s *StorageTargetService) StartHealthMonitor(ctx context.Context, dispatcher EventDispatcher, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	// notified 跟踪已告警的目标，避免每轮重复
	notified := map[uint]bool{}
	capacityNotified := map[uint]bool{}
	var mu sync.Mutex
	startBackgroundMonitor(s.background, ctx, func(runCtx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				s.runHealthCheckOnce(runCtx, dispatcher, &mu, notified)
				s.runCapacityCheckOnce(runCtx, dispatcher, &mu, capacityNotified)
			}
		}
	})
}

// StorageCapacityWarningThreshold 存储使用率告警阈值（85%）。
// 超过此值视为容量预警，派发 storage_capacity_warning 事件。
// 做成常量而非配置：企业运维场景下 85% 是业界通用预警线，无需用户调整。
const StorageCapacityWarningThreshold = 0.85

// runCapacityCheckOnce 扫描所有支持 StorageAbout 接口的启用存储目标，
// 使用率超过阈值时派发 storage_capacity_warning 事件（避免重复派发）。
// 降到阈值以下（例如清理/扩容后）自动清除记忆。
func (s *StorageTargetService) runCapacityCheckOnce(ctx context.Context, dispatcher EventDispatcher, mu *sync.Mutex, notified map[uint]bool) {
	if dispatcher == nil {
		return
	}
	targets, err := s.targets.List(ctx)
	if err != nil {
		return
	}
	for i := range targets {
		target := targets[i]
		if !target.Enabled {
			continue
		}
		configMap := map[string]any{}
		if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &configMap); err != nil {
			continue
		}
		info, err := s.storageCapacity(ctx, target.Type, configMap)
		if ctx.Err() != nil {
			return
		}
		if err != nil || info == nil || info.Total == nil || info.Used == nil || *info.Total == 0 {
			continue
		}
		usage := float64(*info.Used) / float64(*info.Total)
		mu.Lock()
		alreadyNotified := notified[target.ID]
		if usage >= StorageCapacityWarningThreshold {
			if !alreadyNotified {
				notified[target.ID] = true
				mu.Unlock()
				s.dispatchCapacityWarning(ctx, dispatcher, &target, info, usage)
				continue
			}
		} else {
			delete(notified, target.ID) // 容量回落后允许下次再告警
		}
		mu.Unlock()
	}
}

func (s *StorageTargetService) dispatchCapacityWarning(ctx context.Context, dispatcher EventDispatcher, target *model.StorageTarget, info *storage.StorageUsageInfo, usage float64) {
	title := "BackupX 存储容量预警"
	if info.Scope == "minio_cluster" {
		title = "BackupX MinIO 集群物理容量预警"
	}
	usedGB := float64(*info.Used) / (1 << 30)
	totalGB := float64(*info.Total) / (1 << 30)
	body := fmt.Sprintf("存储目标：%s (类型: %s)\n使用率：%.1f%%\n已用：%.2f GB / 总量：%.2f GB\n建议清理旧备份或扩容。",
		target.Name, target.Type, usage*100, usedGB, totalGB)
	fields := map[string]any{
		"storageTargetId":   target.ID,
		"storageTargetName": target.Name,
		"storageType":       target.Type,
		"usageRate":         usage,
		"usedBytes":         *info.Used,
		"totalBytes":        *info.Total,
	}
	if info.Scope != "" {
		fields["capacityScope"] = info.Scope
	}
	_ = dispatcher.DispatchEvent(ctx, model.NotificationEventStorageCapacity, title, body, fields)
}

// runHealthCheckOnce 对所有启用目标执行一次连接测试并按需派发事件。
// "健康→故障"边沿触发告警；"故障→健康"边沿清除 notified 记忆，允许下次故障再次告警。
func (s *StorageTargetService) runHealthCheckOnce(ctx context.Context, dispatcher EventDispatcher, mu *sync.Mutex, notified map[uint]bool) {
	targets, err := s.targets.List(ctx)
	if err != nil {
		return
	}
	for i := range targets {
		target := targets[i]
		if !target.Enabled {
			continue
		}
		configMap := map[string]any{}
		if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &configMap); err != nil {
			continue
		}
		now := time.Now().UTC()
		testErr := s.probeStorage(ctx, target.Type, configMap)
		if ctx.Err() != nil {
			return
		}
		if testErr != nil {
			if s.applyHealthResult(ctx, &target, now, false, testErr.Error()) {
				s.notifyUnhealthyTransition(ctx, dispatcher, mu, notified, &target, target.LastTestMessage)
			}
			continue
		}
		if !s.applyHealthResult(ctx, &target, now, true, "连接成功") {
			continue
		}
		// 恢复健康：清除告警记忆
		mu.Lock()
		delete(notified, target.ID)
		mu.Unlock()
	}
}

func (s *StorageTargetService) applyHealthResult(ctx context.Context, target *model.StorageTarget, at time.Time, healthy bool, message string) bool {
	target.LastTestedAt = &at
	if healthy {
		target.LastTestStatus = "success"
	} else {
		target.LastTestStatus = "failed"
	}
	target.LastTestMessage = storage.TestMessage(target.LastTestStatus, message)
	saved, err := s.targets.SaveTestResult(ctx, target)
	return err == nil && saved
}

func (s *StorageTargetService) notifyUnhealthyTransition(ctx context.Context, dispatcher EventDispatcher, mu *sync.Mutex, notified map[uint]bool, target *model.StorageTarget, message string) {
	if dispatcher == nil {
		return
	}
	mu.Lock()
	already := notified[target.ID]
	if !already {
		notified[target.ID] = true
	}
	mu.Unlock()
	// 仅在上次状态是 success / unknown 且本次是 failed 时首次告警；
	// 已告警过的持续故障不重复发送（等 resetInterval 或恢复后重新触发）。
	if already {
		return
	}
	title := "BackupX 存储目标连接失败"
	body := fmt.Sprintf("存储目标：%s (类型: %s)\n错误：%s", target.Name, target.Type, message)
	fields := map[string]any{
		"storageTargetId":   target.ID,
		"storageTargetName": target.Name,
		"storageType":       target.Type,
		"error":             message,
	}
	_ = dispatcher.DispatchEvent(ctx, model.NotificationEventStorageUnhealthy, title, body, fields)
}

func (s *StorageTargetService) storageTestConfig(ctx context.Context, input StorageTargetTestInput) (*model.StorageTarget, map[string]any, error) {
	var existing *model.StorageTarget
	if input.TargetID != nil {
		var err error
		existing, err = s.targets.FindByID(ctx, *input.TargetID)
		if err != nil {
			return nil, nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
		}
		if existing == nil {
			return nil, nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", nil)
		}
		if input.Payload.Type == "" && input.Payload.Name == "" && input.Payload.Config == nil {
			config, err := s.decryptTargetConfig(existing)
			if err != nil {
				return nil, nil, apperror.Internal("STORAGE_TARGET_DECRYPT_FAILED", "无法解密存储目标配置", err)
			}
			return existing, config, nil
		}
	}
	// 草稿只在内存中合并配置，不保存测试状态，也不额外创建一次客户端。
	config, _, err := s.prepareConfig(existing, input.Payload)
	if err != nil {
		return nil, nil, err
	}
	return &model.StorageTarget{Type: input.Payload.Type}, config, nil
}

func (s *StorageTargetService) probeStorage(ctx context.Context, kind string, config map[string]any) error {
	probe, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	provider, err := s.registry.Create(probe, storage.ParseProviderType(kind), config)
	if err != nil {
		return err
	}
	return errors.Join(storage.RedactError(provider.TestConnection(probe)), storage.CloseProvider(ctx, provider))
}

func (s *StorageTargetService) buildStorageTarget(ctx context.Context, existing *model.StorageTarget, input StorageTargetUpsertInput) (*model.StorageTarget, error) {
	configMap, changed, err := s.prepareConfig(existing, input)
	if err != nil {
		return nil, err
	}
	var ciphertext string
	if existing != nil && !changed {
		// 改名、停用和修改备注不改变连接身份，保留在途备份核对的配置版本。
		ciphertext = existing.ConfigCiphertext
	} else {
		provider, err := s.registry.Create(ctx, storage.ParseProviderType(input.Type), configMap)
		if err != nil {
			return nil, apperror.BadRequest("STORAGE_TARGET_INVALID_CONFIG", err.Error(), err)
		}
		if err := storage.CloseProvider(ctx, provider); err != nil {
			return nil, apperror.Internal("STORAGE_TARGET_CLOSE_FAILED", "无法释放存储连接", err)
		}
		ciphertext, err = s.cipher.EncryptJSON(configMap)
		if err != nil {
			return nil, apperror.Internal("STORAGE_TARGET_ENCRYPT_FAILED", "无法保存存储目标配置", err)
		}
	}
	quota := input.QuotaBytes
	if quota < 0 {
		quota = 0
	}
	item := &model.StorageTarget{
		Name:             strings.TrimSpace(input.Name),
		Type:             input.Type,
		Description:      strings.TrimSpace(input.Description),
		Enabled:          input.Enabled,
		ConfigCiphertext: ciphertext,
		ConfigVersion:    1,
		LastTestStatus:   "unknown",
		QuotaBytes:       quota,
	}
	if existing != nil {
		item.Starred = existing.Starred
		item.ConfigVersion = existing.ConfigVersion
		if !changed {
			item.LastTestedAt = existing.LastTestedAt
			item.LastTestStatus = existing.LastTestStatus
			item.LastTestMessage = existing.LastTestMessage
		}
	}
	return item, nil
}

func (s *StorageTargetService) prepareConfig(existing *model.StorageTarget, input StorageTargetUpsertInput) (map[string]any, bool, error) {
	if err := s.validateType(input.Type); err != nil {
		return nil, false, err
	}
	var previous map[string]any
	if existing != nil {
		if input.ExpectedUpdatedAt != nil && !existing.UpdatedAt.Equal(*input.ExpectedUpdatedAt) {
			return nil, false, storageTargetChanged()
		}
		if existing.Type != input.Type {
			return nil, false, apperror.BadRequest("STORAGE_TARGET_TYPE_IMMUTABLE", "不支持直接修改存储目标类型", nil)
		}
		existingMap, err := s.decryptTargetConfig(existing)
		if err != nil {
			return nil, false, apperror.Internal("STORAGE_TARGET_DECRYPT_FAILED", "无法读取现有存储目标配置", err)
		}
		previous = existingMap
	}
	configMap, err := s.mergeStorageCredentials(input.Type, previous, input.Config, input.PasswordFormat)
	if err != nil {
		return nil, false, err
	}
	return configMap, !reflect.DeepEqual(configMap, previous), nil
}

func (s *StorageTargetService) decryptTargetConfig(item *model.StorageTarget) (map[string]any, error) {
	var configMap map[string]any
	if err := s.cipher.DecryptJSON(item.ConfigCiphertext, &configMap); err != nil {
		return nil, err
	}
	return configMap, nil
}

func (s *StorageTargetService) validateType(providerType string) error {
	if _, ok := s.registry.Factory(storage.ParseProviderType(providerType)); !ok {
		return apperror.BadRequest("STORAGE_PROVIDER_UNSUPPORTED", "不支持的存储类型", fmt.Errorf("provider %s not found", providerType))
	}
	return nil
}

func toStorageTargetSummary(item *model.StorageTarget) StorageTargetSummary {
	return StorageTargetSummary{
		ID:              item.ID,
		Name:            item.Name,
		Type:            item.Type,
		Description:     item.Description,
		Enabled:         item.Enabled,
		Starred:         item.Starred,
		ConfigVersion:   item.ConfigVersion,
		LastTestedAt:    item.LastTestedAt,
		LastTestStatus:  item.LastTestStatus,
		LastTestMessage: storage.TestMessage(item.LastTestStatus, item.LastTestMessage),
		QuotaBytes:      item.QuotaBytes,
		UpdatedAt:       item.UpdatedAt,
	}
}

func sanitizeMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return "操作失败"
	}
	if len(message) > 255 {
		return message[:255]
	}
	return message
}

func cloneMap(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

type StorageTargetUsage struct {
	TargetID   uint   `json:"targetId"`
	TargetName string `json:"targetName"`
	repository.StorageAmounts
	StorageCapacity
}
type StorageCapacity struct {
	DiskUsage     *storage.StorageUsageInfo `json:"diskUsage,omitempty"`
	CapacityError string                    `json:"capacityError,omitempty"`
}

func (s *StorageTargetService) GetUsage(ctx context.Context, id uint) (*StorageTargetUsage, error) {
	return s.loadUsage(ctx, id, true)
}

func (s *StorageTargetService) GetCapacity(ctx context.Context, id uint) (*StorageCapacity, error) {
	usage, err := s.loadUsage(ctx, id, false)
	if err != nil {
		return nil, err
	}
	return &usage.StorageCapacity, nil
}

func (s *StorageTargetService) loadUsage(ctx context.Context, id uint, includeRecorded bool) (*StorageTargetUsage, error) {
	target, err := s.targets.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if target == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", fmt.Errorf("storage target %d not found", id))
	}
	result := &StorageTargetUsage{TargetID: id, TargetName: target.Name}
	if includeRecorded && s.records != nil {
		amounts, usageErr := s.records.TargetStorageUsage(ctx, id, 0)
		if usageErr != nil {
			return nil, apperror.Internal("STORAGE_TARGET_USAGE_FAILED", "无法统计存储目标的备份记录", usageErr)
		}
		result.StorageAmounts = amounts.StorageAmounts
	}
	if !target.Enabled {
		return result, nil
	}
	// 尝试查询远端真实存储空间（部分后端如 local/Google Drive/WebDAV 支持）
	configMap := map[string]any{}
	if decryptErr := s.cipher.DecryptJSON(target.ConfigCiphertext, &configMap); decryptErr != nil {
		result.CapacityError = "无法读取存储配置，请检查目标配置。"
		return result, nil
	}
	diskUsage, aboutErr := s.storageCapacity(ctx, target.Type, configMap)
	switch {
	case aboutErr == nil:
		result.DiskUsage = diskUsage
	case errors.Is(aboutErr, storage.ErrCapacityUnsupported):
		// 未提供物理容量的后端仍可展示记录大小与软配额。
	case storage.ParseProviderType(target.Type) == storage.TypeS3 && configMap["minioCapacity"] == true:
		result.CapacityError = "MinIO 容量查询失败，请检查监控 Token、访问权限和网络连接。"
	default:
		result.CapacityError = "存储容量查询失败，请检查访问权限和网络连接。"
	}
	return result, nil
}

func (s *StorageTargetService) storageCapacity(ctx context.Context, kind string, config map[string]any) (*storage.StorageUsageInfo, error) {
	probe, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	provider, err := s.registry.Create(probe, storage.ParseProviderType(kind), config)
	if err != nil {
		return nil, err
	}
	about, ok := provider.(storage.StorageAbout)
	if !ok {
		return nil, errors.Join(storage.ErrCapacityUnsupported, storage.CloseProvider(ctx, provider))
	}
	info, err := about.About(probe)
	return info, errors.Join(err, storage.CloseProvider(ctx, provider))
}
