package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"gorm.io/gorm"
)

// TaskTemplateService 管理任务模板 + 一键批量创建任务。
type TaskTemplateService struct {
	templates repository.TaskTemplateRepository
	tasks     *BackupTaskService
}

func NewTaskTemplateService(templates repository.TaskTemplateRepository, tasks *BackupTaskService) *TaskTemplateService {
	return &TaskTemplateService{templates: templates, tasks: tasks}
}

type TaskTemplateSummary struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	TaskType    string `json:"taskType"`
	CreatedBy   string `json:"createdBy"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type TaskTemplateDetail struct {
	TaskTemplateSummary
	Payload      BackupTaskUpsertInput `json:"payload"`
	MaskedFields []string              `json:"maskedFields,omitempty"`
}

// TaskTemplateUpsertInput 创建/更新模板时的输入。
// Payload 字段与 BackupTaskUpsertInput 复用同一结构。
type TaskTemplateUpsertInput struct {
	ExpectedUpdatedAt string                `json:"expectedUpdatedAt,omitempty" binding:"max=64"`
	Name              string                `json:"name" binding:"required,min=1,max=128"`
	Description       string                `json:"description" binding:"max=500"`
	Payload           BackupTaskUpsertInput `json:"payload" binding:"required"`
}

// TaskTemplateApplyInput 应用模板批量创建任务。
// 每个 Variables 条目会用 Variables 中的字段覆盖模板 Payload 生成一个新任务：
//   - name 必填（覆盖模板 Name，任务命名）
//   - sourcePath / sourcePaths / dbHost / dbName / dbPath 若提供则覆盖
type TaskTemplateApplyInput struct {
	ExpectedUpdatedAt string                  `json:"expectedUpdatedAt,omitempty" binding:"max=64"`
	Variables         []TaskTemplateVariables `json:"variables" binding:"required,min=1,max=100"`
}

type TaskTemplateVariables struct {
	Name        string   `json:"name" binding:"required,min=1,max=100"`
	SourcePath  string   `json:"sourcePath"`
	SourcePaths []string `json:"sourcePaths"`
	DBHost      string   `json:"dbHost"`
	DBPassword  string   `json:"dbPassword,omitempty"`
	DBName      string   `json:"dbName"`
	DBPath      string   `json:"dbPath"`
	Tags        string   `json:"tags"`
	NodeID      *uint    `json:"nodeId"`
}

// TaskTemplateApplyResult 单个任务的创建结果。
type TaskTemplateApplyResult struct {
	Name    string `json:"name"`
	TaskID  uint   `json:"taskId,omitempty"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

func (s *TaskTemplateService) List(ctx context.Context) ([]TaskTemplateSummary, error) {
	items, err := s.templates.List(ctx)
	if err != nil {
		return nil, apperror.Internal("TASK_TEMPLATE_LIST_FAILED", "无法获取任务模板列表", err)
	}
	result := make([]TaskTemplateSummary, 0, len(items))
	for i := range items {
		result = append(result, toTemplateSummary(&items[i]))
	}
	return result, nil
}

func (s *TaskTemplateService) Get(ctx context.Context, id uint) (*TaskTemplateDetail, error) {
	detail, err := s.loadTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if detail.Payload.DBPassword != "" {
		detail.Payload.DBPassword = ""
		detail.MaskedFields = []string{"dbPassword"}
	}
	return detail, nil
}

// 仅在服务内部加载实际参数。详情和增改响应统一走 Get 脱敏。
func (s *TaskTemplateService) loadTemplate(ctx context.Context, id uint) (*TaskTemplateDetail, error) {
	item, err := s.templates.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("TASK_TEMPLATE_GET_FAILED", "无法获取任务模板", err)
	}
	if item == nil {
		return nil, apperror.New(404, "TASK_TEMPLATE_NOT_FOUND", "任务模板不存在", nil)
	}
	payload, err := s.decodePayload(item.Payload)
	if err != nil {
		return nil, err
	}
	detail := &TaskTemplateDetail{TaskTemplateSummary: toTemplateSummary(item), Payload: payload}
	return detail, nil
}

const encryptedTemplatePrefix = "encrypted:v1:"

func (s *TaskTemplateService) decodePayload(raw string) (BackupTaskUpsertInput, error) {
	payload := DefaultBackupTaskInput()
	var err error
	if value, ok := strings.CutPrefix(raw, encryptedTemplatePrefix); ok {
		if s.tasks == nil || s.tasks.cipher == nil {
			return payload, apperror.Internal("TASK_TEMPLATE_CIPHER_MISSING", "未配置任务模板加密服务", nil)
		}
		err = s.tasks.cipher.DecryptJSON(value, &payload)
	} else {
		// 历史模板在下次保存时转换，不在只读请求中写库。
		err = json.Unmarshal([]byte(raw), &payload)
	}
	if err != nil {
		return BackupTaskUpsertInput{}, apperror.Internal("TASK_TEMPLATE_DECODE_FAILED", "无法读取任务模板内容", err)
	}
	return payload, nil
}

func (s *TaskTemplateService) encodePayload(payload BackupTaskUpsertInput, previous *model.TaskTemplate) (string, error) {
	if s.tasks == nil || s.tasks.cipher == nil {
		return "", apperror.Internal("TASK_TEMPLATE_CIPHER_MISSING", "未配置任务模板加密服务", nil)
	}
	kind := normalizeBackupTaskType(payload.Type)
	password := strings.TrimSpace(payload.DBPassword)
	if kind == model.BackupTaskTypeFile || kind == model.BackupTaskTypeSQLite {
		payload.DBPassword = ""
	} else if password == "" || password == backupTaskMaskedValue {
		payload.DBPassword = ""
		if previous != nil && normalizeBackupTaskType(previous.TaskType) == kind {
			old, err := s.decodePayload(previous.Payload)
			if err != nil {
				return "", err
			}
			if !sameDatabaseLogin(old, payload) {
				return "", apperror.BadRequest("TASK_TEMPLATE_PASSWORD_REQUIRED", "数据库连接或执行位置变更，请重新填写模板密码", nil)
			}
			payload.DBPassword = old.DBPassword
		}
		if payload.DBPassword == "" || payload.DBPassword == backupTaskMaskedValue {
			return "", apperror.BadRequest("TASK_TEMPLATE_PASSWORD_REQUIRED", "请为数据库模板填写密码", nil)
		}
	}
	value, err := s.tasks.cipher.EncryptJSON(payload)
	if err != nil {
		return "", apperror.Internal("TASK_TEMPLATE_ENCODE_FAILED", "无法保存模板参数", err)
	}
	return encryptedTemplatePrefix + value, nil
}

func (s *TaskTemplateService) Create(ctx context.Context, createdBy string, input TaskTemplateUpsertInput) (*TaskTemplateDetail, error) {
	if strings.TrimSpace(input.Name) == "" {
		return nil, apperror.BadRequest("TASK_TEMPLATE_INVALID", "名称不能为空", nil)
	}
	existing, err := s.templates.FindByName(ctx, strings.TrimSpace(input.Name))
	if err != nil {
		return nil, apperror.Internal("TASK_TEMPLATE_LOOKUP_FAILED", "无法校验模板名", err)
	}
	if existing != nil {
		return nil, apperror.Conflict("TASK_TEMPLATE_NAME_EXISTS", "模板名称已存在", nil)
	}
	encoded, err := s.encodePayload(input.Payload, nil)
	if err != nil {
		return nil, err
	}
	item := &model.TaskTemplate{
		Name:        strings.TrimSpace(input.Name),
		Description: strings.TrimSpace(input.Description),
		TaskType:    strings.TrimSpace(input.Payload.Type),
		Payload:     encoded,
		CreatedBy:   strings.TrimSpace(createdBy),
	}
	if err := s.templates.Create(ctx, item); err != nil {
		return nil, apperror.Internal("TASK_TEMPLATE_CREATE_FAILED", "无法创建任务模板", err)
	}
	return s.Get(ctx, item.ID)
}

func (s *TaskTemplateService) Update(ctx context.Context, id uint, input TaskTemplateUpsertInput) (*TaskTemplateDetail, error) {
	item, err := s.templates.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("TASK_TEMPLATE_GET_FAILED", "无法获取任务模板", err)
	}
	if item == nil {
		return nil, apperror.New(404, "TASK_TEMPLATE_NOT_FOUND", "任务模板不存在", nil)
	}
	if input.ExpectedUpdatedAt != "" && input.ExpectedUpdatedAt != item.UpdatedAt.Format(time.RFC3339Nano) {
		return nil, staleTemplate()
	}
	if strings.TrimSpace(input.Name) == "" {
		return nil, apperror.BadRequest("TASK_TEMPLATE_INVALID", "名称不能为空", nil)
	}
	encoded, err := s.encodePayload(input.Payload, item)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Name) != item.Name {
		dup, err := s.templates.FindByName(ctx, strings.TrimSpace(input.Name))
		if err != nil {
			return nil, apperror.Internal("TASK_TEMPLATE_LOOKUP_FAILED", "无法校验模板名", err)
		}
		if dup != nil && dup.ID != id {
			return nil, apperror.Conflict("TASK_TEMPLATE_NAME_EXISTS", "模板名称已存在", nil)
		}
	}
	item.Name = strings.TrimSpace(input.Name)
	item.Description = strings.TrimSpace(input.Description)
	item.TaskType = strings.TrimSpace(input.Payload.Type)
	item.Payload = encoded
	if err := s.templates.Update(ctx, item); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, staleTemplate()
		}
		return nil, apperror.Internal("TASK_TEMPLATE_UPDATE_FAILED", "无法更新任务模板", err)
	}
	return s.Get(ctx, item.ID)
}

func staleTemplate() error {
	return apperror.Conflict("TASK_TEMPLATE_CHANGED", "模板已变更，请重新打开核对参数", nil)
}

func (s *TaskTemplateService) Delete(ctx context.Context, id uint) error {
	item, err := s.templates.FindByID(ctx, id)
	if err != nil {
		return apperror.Internal("TASK_TEMPLATE_GET_FAILED", "无法获取任务模板", err)
	}
	if item == nil {
		return apperror.New(404, "TASK_TEMPLATE_NOT_FOUND", "任务模板不存在", nil)
	}
	return s.templates.Delete(ctx, id)
}

// Apply 从模板批量创建任务。best-effort：单个失败不影响其他。
// 每行按 name 覆盖任务名，其他字段非空则覆盖。显式 nodeId=0 表示本机。
func (s *TaskTemplateService) Apply(ctx context.Context, id uint, input TaskTemplateApplyInput) ([]TaskTemplateApplyResult, error) {
	if len(input.Variables) == 0 || len(input.Variables) > 100 {
		return nil, apperror.BadRequest("TASK_TEMPLATE_INVALID", "每次可创建 1 至 100 个任务", nil)
	}
	template, err := s.loadTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if input.ExpectedUpdatedAt != "" && input.ExpectedUpdatedAt != template.UpdatedAt {
		return nil, staleTemplate()
	}
	if s.tasks == nil {
		return nil, apperror.Internal("TASK_TEMPLATE_APPLY_UNAVAILABLE", "任务创建服务未注入", nil)
	}
	results := make([]TaskTemplateApplyResult, 0, len(input.Variables))
	for _, v := range input.Variables {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		payload := mergeVariables(template.Payload, v)
		result := TaskTemplateApplyResult{Name: payload.Name}
		kind := normalizeBackupTaskType(payload.Type)
		if kind != model.BackupTaskTypeFile && kind != model.BackupTaskTypeSQLite {
			switch password := strings.TrimSpace(v.DBPassword); {
			case utf8.RuneCountInString(v.DBPassword) > 255:
				result.Error = "数据库密码不能超过 255 个字符"
			case password != "" && password != backupTaskMaskedValue:
				payload.DBPassword = v.DBPassword
			case !sameDatabaseLogin(template.Payload, payload):
				result.Error = "数据库连接或执行位置变更，请为此任务重新填写密码"
			}
			if result.Error != "" {
				results = append(results, result)
				continue
			}
		}
		if result.Error = validateTemplateVariables(payload); result.Error != "" {
			results = append(results, result)
			continue
		}
		detail, createErr := s.tasks.Create(ctx, payload)
		if createErr != nil {
			if appErr, ok := createErr.(*apperror.AppError); ok {
				result.Error = appErr.Message
			} else {
				result.Error = "无法创建备份任务"
			}
		} else {
			result.Success = true
			result.TaskID = detail.ID
		}
		results = append(results, result)
	}
	return results, nil
}

// 批量接口不能用 dive 拒绝整批，逐行执行与单个任务相同的字段长度约束。
func validateTemplateVariables(payload BackupTaskUpsertInput) string {
	if payload.Name == "" || utf8.RuneCountInString(payload.Name) > 100 {
		return "任务名称须为 1 至 100 个字符"
	}
	if utf8.RuneCountInString(payload.Tags) > 500 {
		return "标签不能超过 500 个字符"
	}
	if utf8.RuneCountInString(payload.DBHost) > 255 || utf8.RuneCountInString(payload.DBName) > 255 {
		return "数据库主机和名称分别不能超过 255 个字符"
	}
	if utf8.RuneCountInString(payload.DBPath) > 500 {
		return "数据库文件路径不能超过 500 个字符"
	}
	for _, path := range resolveSourcePaths(payload) {
		if utf8.RuneCountInString(path) > 500 {
			return "单条源路径不能超过 500 个字符"
		}
	}
	return ""
}

// mergeVariables 把 Variables 覆盖到模板 Payload 上。返回一个新的 Input（不污染模板）。
func mergeVariables(base BackupTaskUpsertInput, v TaskTemplateVariables) BackupTaskUpsertInput {
	out := base
	out.Name = strings.TrimSpace(v.Name)
	if len(v.SourcePaths) > 0 || strings.TrimSpace(v.SourcePath) != "" {
		out.SourcePath = strings.TrimSpace(v.SourcePath)
		out.SourcePaths = resolveSourcePaths(BackupTaskUpsertInput{SourcePath: v.SourcePath, SourcePaths: v.SourcePaths})
		if len(out.SourcePaths) > 0 {
			out.SourcePath = out.SourcePaths[0]
		}
	}
	if strings.TrimSpace(v.DBHost) != "" {
		out.DBHost = strings.TrimSpace(v.DBHost)
	}
	if strings.TrimSpace(v.DBName) != "" {
		out.DBName = strings.TrimSpace(v.DBName)
	}
	if strings.TrimSpace(v.DBPath) != "" {
		out.DBPath = strings.TrimSpace(v.DBPath)
	}
	if strings.TrimSpace(v.Tags) != "" {
		out.Tags = strings.TrimSpace(v.Tags)
	}
	if v.NodeID != nil {
		out.NodeID = *v.NodeID
		out.NodePoolTag = ""
	}
	return out
}

func toTemplateSummary(item *model.TaskTemplate) TaskTemplateSummary {
	return TaskTemplateSummary{
		ID:          item.ID,
		Name:        item.Name,
		Description: item.Description,
		TaskType:    item.TaskType,
		CreatedBy:   item.CreatedBy,
		CreatedAt:   item.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:   item.UpdatedAt.Format(time.RFC3339Nano),
	}
}
