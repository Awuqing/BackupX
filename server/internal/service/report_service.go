package service

import (
	"context"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/repository"
)

type complianceSnapshots interface {
	ListComplianceSnapshots(context.Context, time.Time, time.Time) ([]repository.ComplianceSnapshot, error)
}

// ReportService 按任务生成可归档的合规证据。
type ReportService struct {
	tasks complianceSnapshots
}

func NewReportService(tasks complianceSnapshots) *ReportService {
	return &ReportService{tasks: tasks}
}

// ComplianceTaskRow 单个备份任务的合规明细行。
type ComplianceTaskRow struct {
	repository.ComplianceSnapshot
	SuccessRate float64 `json:"successRate"`
	Compliant   bool    `json:"compliant"`
	Risk        string  `json:"risk"`
	RiskReason  string  `json:"riskReason,omitempty"`
}

// ComplianceSummary 报表汇总。
type ComplianceSummary struct {
	TotalTasks         int     `json:"totalTasks"`
	EnabledTasks       int     `json:"enabledTasks"`
	CompliantTasks     int     `json:"compliantTasks"`
	AtRiskTasks        int     `json:"atRiskTasks"`
	EncryptedTasks     int     `json:"encryptedTasks"`
	OverallSuccessRate float64 `json:"overallSuccessRate"`
	TotalProtectedB    int64   `json:"totalProtectedBytes"`
}

// ComplianceReport 完整合规报表。
type ComplianceReport struct {
	GeneratedAt time.Time           `json:"generatedAt"`
	RangeDays   int                 `json:"rangeDays"`
	Summary     ComplianceSummary   `json:"summary"`
	Tasks       []ComplianceTaskRow `json:"tasks"`
}

const (
	reportMinDays = 1
	reportMaxDays = 365
)

// ComplianceReport 生成最近 days 天的合规报表。
func (s *ReportService) ComplianceReport(ctx context.Context, days int) (*ComplianceReport, error) {
	if days < reportMinDays || days > reportMaxDays {
		return nil, apperror.BadRequest("REPORT_RANGE_INVALID",
			"统计天数需在 1-365 之间", nil)
	}
	now := time.Now().UTC()
	since := now.AddDate(0, 0, -days)
	tasks, err := s.tasks.ListComplianceSnapshots(ctx, since, now)
	if err != nil {
		return nil, apperror.Internal("REPORT_RECORDS_FAILED", "无法读取合规报表数据", err)
	}

	report := &ComplianceReport{GeneratedAt: now, RangeDays: days, Tasks: make([]ComplianceTaskRow, 0, len(tasks))}
	var completed, totalSuccess int
	for _, task := range tasks {
		row := buildComplianceRow(task, now)
		report.Tasks = append(report.Tasks, row)

		report.Summary.TotalTasks++
		if task.Enabled {
			report.Summary.EnabledTasks++
		}
		if task.Encrypted {
			report.Summary.EncryptedTasks++
		}
		switch row.Risk {
		case "ok":
			report.Summary.CompliantTasks++
		case "at_risk":
			report.Summary.AtRiskTasks++
		}
		report.Summary.TotalProtectedB += row.ProtectedBytes
		completed += row.Successes + row.Failures
		totalSuccess += row.Successes
	}
	report.Summary.OverallSuccessRate = completedRate(totalSuccess, completed)
	return report, nil
}

// 风险只取决于启用状态和最近一次成功备份的 RPO。验证状态、加密和时间窗口独立呈现。
func buildComplianceRow(snapshot repository.ComplianceSnapshot, now time.Time) ComplianceTaskRow {
	row := ComplianceTaskRow{ComplianceSnapshot: snapshot}
	row.SuccessRate = completedRate(row.Successes, row.Successes+row.Failures)
	switch {
	case !row.Enabled:
		row.Risk = "not_applicable"
	case row.LastSuccessAt == nil:
		row.Risk, row.RiskReason = "at_risk", "never_succeeded"
	case row.SLAHoursRPO > 0 && now.Sub(*row.LastSuccessAt).Hours() > float64(row.SLAHoursRPO):
		row.Risk, row.RiskReason = "at_risk", "rpo_exceeded"
	default:
		row.Risk, row.Compliant = "ok", true
	}
	return row
}

// 与仪表盘一致，执行中的备份计入总次数，但不进入成功率分母。
func completedRate(success, completed int) float64 {
	if completed == 0 {
		return 0
	}
	rate := float64(success) / float64(completed)
	rounded := float64(int(rate*10000+0.5)) / 10000
	if rounded == 0 || rounded == 1 {
		return rate
	}
	return rounded
}
