package http

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type ReportHandler struct {
	service *service.ReportService
}

func NewReportHandler(reportService *service.ReportService) *ReportHandler {
	return &ReportHandler{service: reportService}
}

func reportDays(c *gin.Context) int {
	value := strings.TrimSpace(c.Query("days"))
	if value == "" {
		return 30
	}
	days, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return days
}

// Compliance 返回 JSON 合规报表（按任务的备份合规证据 + 汇总）。
func (h *ReportHandler) Compliance(c *gin.Context) {
	payload, err := h.service.ComplianceReport(c.Request.Context(), reportDays(c))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, payload)
}

// ComplianceCSV 把合规报表导出为 CSV（供审计归档）。带 UTF-8 BOM 以便 Excel 正确识别中文。
func (h *ReportHandler) ComplianceCSV(c *gin.Context) {
	filter := reportFilter{risk: c.Query("risk"), verification: c.Query("verification"), query: strings.ToLower(strings.TrimSpace(c.Query("q")))}
	if !filter.valid() {
		response.Error(c, apperror.BadRequest("REPORT_FILTER_INVALID", "报表筛选条件不合法", nil))
		return
	}
	report, err := h.service.ComplianceReport(c.Request.Context(), reportDays(c))
	if err != nil {
		response.Error(c, err)
		return
	}
	filename := fmt.Sprintf("backupx-compliance-%s.csv", report.GeneratedAt.Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	if err := writeComplianceCSV(c.Writer, report, filter); err != nil {
		c.Error(err)
	}
}

type reportFilter struct {
	risk, verification, query string
}

func (f reportFilter) valid() bool {
	switch f.risk {
	case "", "ok", "at_risk", "not_applicable":
	default:
		return false
	}
	switch f.verification {
	case "", "success", "failed", "running", "missing", "no_backup":
	default:
		return false
	}
	return len([]rune(f.query)) <= 128
}

func (f reportFilter) matches(row *service.ComplianceTaskRow) bool {
	if f.risk != "" && f.risk != row.Risk {
		return false
	}
	state := row.VerificationStatus
	if row.LastSuccessAt == nil {
		state = "no_backup"
	} else if state == "" {
		state = "missing"
	}
	if f.verification != "" && f.verification != state {
		return false
	}
	if f.query == "" {
		return true
	}
	if strings.HasPrefix(f.query, "#") {
		return f.query == fmt.Sprintf("#%d", row.TaskID)
	}
	for _, value := range []string{row.TaskName, row.Type, row.NodeName, row.NodePoolTag} {
		if strings.Contains(strings.ToLower(value), f.query) {
			return true
		}
	}
	return false
}

// 防止电子表格软件将用户命名的任务或节点当作公式。
func csvText(value string) string {
	if first := strings.TrimSpace(value); first != "" && strings.ContainsAny(first[:1], "=+-@") {
		return "'" + value
	}
	return value
}

func csvSuccessRate(row *service.ComplianceTaskRow) string {
	switch {
	case row.Successes+row.Failures == 0:
		return ""
	case row.SuccessRate > 0 && row.SuccessRate < 0.0001:
		return "<0.01%"
	case row.SuccessRate < 1 && row.SuccessRate > 0.9999:
		return ">99.99%"
	default:
		return fmt.Sprintf("%.2f%%", row.SuccessRate*100)
	}
}

func writeComplianceCSV(dst io.Writer, report *service.ComplianceReport, filter reportFilter) error {
	if _, err := io.WriteString(dst, "\ufeff"); err != nil {
		return err
	}
	w := csv.NewWriter(dst)
	if err := w.Write([]string{
		"任务ID", "任务名", "类型", "启用", "节点", "加密", "保留天数", "SLA(RPO小时)",
		"周期内运行", "成功", "失败", "成功率", "最近状态", "最近运行(UTC)", "最近成功(UTC)", "保护字节数", "合规判定",
		"风险原因", "最近记录ID", "最近成功记录ID", "节点池", "最近成功备份的验证ID", "验证模式", "验证结果", "验证开始(UTC)", "周期内运行中",
	}); err != nil {
		return err
	}
	id := func(n uint) string {
		if n == 0 {
			return ""
		}
		return strconv.FormatUint(uint64(n), 10)
	}
	for i := range report.Tasks {
		row := &report.Tasks[i]
		if !filter.matches(row) {
			continue
		}
		if err := w.Write([]string{
			id(row.TaskID), csvText(row.TaskName), row.Type, boolCN(row.Enabled), csvText(row.NodeName), boolCN(row.Encrypted),
			strconv.Itoa(row.RetentionDays), strconv.Itoa(row.SLAHoursRPO), strconv.Itoa(row.TotalRuns),
			strconv.Itoa(row.Successes), strconv.Itoa(row.Failures), csvSuccessRate(row),
			row.LastStatus, fmtTimePtr(row.LastRunAt), fmtTimePtr(row.LastSuccessAt), strconv.FormatInt(row.ProtectedBytes, 10), row.Risk,
			row.RiskReason, id(row.LastRecordID), id(row.LastSuccessID), csvText(row.NodePoolTag), id(row.VerificationID),
			row.VerificationMode, row.VerificationStatus, fmtTimePtr(row.VerificationAt),
			strconv.Itoa(row.TotalRuns - row.Successes - row.Failures),
		}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func boolCN(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

func fmtTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}
