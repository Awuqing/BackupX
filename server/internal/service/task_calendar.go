package service

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/repository"
	"github.com/robfig/cron/v3"
)

const (
	calendarMaxDays      = 7
	calendarHorizon      = 28
	calendarEventLimit   = 12000
	calendarRuleDayLimit = 1500 // 覆盖夏令时回拨时每分钟一次的 25 小时。
)

type TaskCalendar struct {
	GeneratedAt time.Time                 `json:"generatedAt"`
	TimeZone    string                    `json:"timeZone"`
	Dates       []string                  `json:"dates"`
	Tasks       []repository.CalendarTask `json:"tasks"`
	Events      []CalendarEvent           `json:"events"`
	Issues      []CalendarIssue           `json:"issues"`
	Truncated   bool                      `json:"truncated"`
}

type CalendarEvent struct {
	TaskID        uint      `json:"taskId"`
	Kind          string    `json:"kind"`
	At            time.Time `json:"at"`
	OutsideWindow bool      `json:"outsideWindow"`
}

type CalendarIssue struct {
	TaskID uint   `json:"taskId"`
	Kind   string `json:"kind"`
	Code   string `json:"code"`
}

type CalendarPreviewInput struct {
	TaskID   uint   `json:"taskId"`
	Kind     string `json:"kind"`
	CronExpr string `json:"cronExpr"`
	Offset   int    `json:"offset"`
	Days     int    `json:"days"`
}

// Calendar 按 Master 当地自然日预测已保存计划，不注册任务，也不检查节点在线状态。
func (s *BackupTaskService) Calendar(ctx context.Context, offset, days int, taskID uint) (*TaskCalendar, error) {
	tasks, anchors, err := s.calendarSource(ctx, offset, days, taskID)
	if err != nil {
		return nil, err
	}
	return buildTaskCalendar(ctx, time.Now(), offset, days, tasks, anchors)
}

// PreviewCalendar 只在副本上替换指定计划。试排 @every 假定此刻重新登记，另一条计划保留原锚点。
func (s *BackupTaskService) PreviewCalendar(ctx context.Context, input CalendarPreviewInput) (*TaskCalendar, error) {
	expr := strings.TrimSpace(input.CronExpr)
	if input.TaskID == 0 || uint64(input.TaskID) > math.MaxInt64 || (input.Kind != "backup" && input.Kind != "verify") ||
		expr == "" || utf8.RuneCountInString(input.CronExpr) > 64 {
		return nil, apperror.BadRequest("BACKUP_TASK_CALENDAR_INVALID", "请检查试排的任务编号、计划类型及 Cron 表达式", nil)
	}
	tasks, anchors, err := s.calendarSource(ctx, input.Offset, input.Days, input.TaskID)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, apperror.New(http.StatusNotFound, "BACKUP_TASK_NOT_FOUND", "备份任务不存在", nil)
	}
	task := tasks[0]
	if !task.Enabled || (input.Kind == "backup" && strings.TrimSpace(task.CronExpr) == "") ||
		(input.Kind == "verify" && (!task.VerifyEnabled || strings.TrimSpace(task.VerifyCronExpr) == "")) {
		return nil, apperror.Conflict("BACKUP_TASK_CHANGED", "该任务已停用或没有启用对应的定时计划，请刷新日历", nil)
	}
	now := time.Now()
	preview, err := scheduleTriggers(expr, "", now, 1, "")
	if err != nil {
		return nil, err
	}
	next := anchors[task.ID]
	if input.Kind == "backup" {
		task.CronExpr, next.Backup = expr, preview[0].At
	} else {
		task.VerifyCronExpr, next.Verify = expr, preview[0].At
	}
	return buildTaskCalendar(ctx, now, input.Offset, input.Days, []repository.CalendarTask{task}, map[uint]TaskTriggers{task.ID: next})
}

func validateCalendarRange(offset, days int) error {
	if days < 1 || days > calendarMaxDays || offset < 0 || offset > calendarHorizon-days {
		return apperror.BadRequest("BACKUP_TASK_CALENDAR_INVALID", "仅可查询从今天起 28 天内连续 1 至 7 天的计划", nil)
	}
	return nil
}

func (s *BackupTaskService) calendarSource(ctx context.Context, offset, days int, taskID uint) ([]repository.CalendarTask, map[uint]TaskTriggers, error) {
	if err := validateCalendarRange(offset, days); err != nil {
		return nil, nil, err
	}
	tasks, err := s.tasks.ListCalendarTasks(ctx, taskID)
	if err != nil {
		return nil, nil, apperror.Internal("BACKUP_TASK_CALENDAR_FAILED", "无法获取任务日历", err)
	}
	var anchors map[uint]TaskTriggers
	for i := range tasks {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		task := &tasks[i]
		if task.Enabled && (strings.Contains(task.CronExpr, "@every") || task.VerifyEnabled && strings.Contains(task.VerifyCronExpr, "@every")) {
			anchors = s.taskTriggers()
			break
		}
	}
	return tasks, anchors, nil
}

type calendarCursor struct {
	taskID   uint
	kind     string
	schedule cron.Schedule
	windows  []backup.MaintenanceWindow
	next     time.Time
	end      time.Time
}

type calendarBuilder struct {
	*TaskCalendar
	bounds  [calendarMaxDays + 1]time.Time
	cursors []calendarCursor
	seen    map[CalendarIssue]bool
}

func buildTaskCalendar(ctx context.Context, now time.Time, offset, days int, tasks []repository.CalendarTask, anchors map[uint]TaskTriggers) (*TaskCalendar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateCalendarRange(offset, days); err != nil {
		return nil, err
	}
	if tasks == nil {
		tasks = []repository.CalendarTask{}
	}
	zone := now.Location().String()
	if zone == "Local" || zone == "" {
		zone, _ = now.Zone()
		if zone == "Local" || zone == "" {
			zone = now.Format("UTC-07:00")
		}
	}
	b := calendarBuilder{
		TaskCalendar: &TaskCalendar{
			GeneratedAt: now.Truncate(time.Second), TimeZone: zone, Tasks: tasks,
			Dates: make([]string, 0, calendarMaxDays), Events: []CalendarEvent{}, Issues: []CalendarIssue{},
		},
		seen: make(map[CalendarIssue]bool),
	}
	for i := 0; i <= days; i++ {
		// 从正午确定日期，避免跳过午夜的时区将 00:00 归到前一天。
		date := time.Date(now.Year(), now.Month(), now.Day()+offset+i, 12, 0, 0, 0, now.Location())
		start := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, now.Location())
		if start.Day() != date.Day() {
			_, start = start.ZoneBounds()
		} else if prev := start.Add(-time.Second); prev.Day() == date.Day() {
			// 若午夜重复且 time.Date 选择了第二次，从前一秒的本地时刻回推首次午夜。
			h, m, s := prev.Clock()
			start = prev.Add(-time.Duration(h*3600+m*60+s) * time.Second)
		}
		b.bounds[i] = start
		if i < days {
			b.Dates = append(b.Dates, date.Format(time.DateOnly))
		}
	}
	for i := range tasks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		task := &tasks[i]
		task.Type = normalizeBackupTaskType(task.Type)
		if !task.Enabled {
			continue
		}
		if task.CronExpr != "" {
			b.addRule(task.ID, "backup", task.CronExpr, task.MaintenanceWindows, anchors[task.ID].Backup)
		}
		if task.VerifyEnabled {
			b.addRule(task.ID, "verify", task.VerifyCronExpr, "", anchors[task.ID].Verify)
		}
	}

	// 每轮为每条规则的每个自然日取一个触发点。已耗尽的游标不再参与下一轮。
	for round := 0; len(b.cursors) > 0; round++ {
		active := b.cursors[:0]
		for _, cursor := range b.cursors {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if round == calendarRuleDayLimit || len(b.Events) == calendarEventLimit {
				b.issue(cursor.taskID, cursor.kind, "limit")
				continue
			}
			b.Events = append(b.Events, CalendarEvent{
				TaskID: cursor.taskID, Kind: cursor.kind, At: cursor.next,
				OutsideWindow: !backup.IsWithinWindow(cursor.next, cursor.windows),
			})
			next := cursor.schedule.Next(cursor.next)
			if next.After(cursor.next) && next.Before(cursor.end) {
				cursor.next = next
				active = append(active, cursor)
			}
		}
		b.cursors = active
	}
	slices.SortFunc(b.Events, func(a, b CalendarEvent) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.TaskID, b.TaskID), cmp.Compare(a.Kind, b.Kind))
	})
	slices.SortFunc(b.Issues, func(a, b CalendarIssue) int {
		return cmp.Or(cmp.Compare(a.TaskID, b.TaskID), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Code, b.Code))
	})
	return b.TaskCalendar, nil
}

func (b *calendarBuilder) issue(taskID uint, kind, code string) {
	issue := CalendarIssue{TaskID: taskID, Kind: kind, Code: code}
	if !b.seen[issue] {
		b.seen[issue] = true
		b.Issues = append(b.Issues, issue)
		b.Truncated = b.Truncated || code == "limit"
	}
}

func (b *calendarBuilder) addRule(taskID uint, kind, expr, windows string, anchor time.Time) {
	if err := backup.ValidateMaintenanceWindows(windows); err != nil {
		// 历史配置仍按调度器的宽松解析规则预测，同时提示用户修正。
		b.issue(taskID, kind, "invalidWindow")
	}
	schedule, err := (backup.TaskCronParser{}).Parse(expr)
	if err != nil {
		b.issue(taskID, kind, "invalidSchedule")
		return
	}
	interval, fixed := schedule.(cron.ConstantDelaySchedule)
	if fixed && anchor.IsZero() {
		b.issue(taskID, kind, "missingAnchor")
		return
	}
	parsed := backup.ParseMaintenanceWindows(windows)
	for i := range b.Dates {
		after := b.bounds[i].Add(-time.Second)
		if after.Before(b.GeneratedAt) {
			after = b.GeneratedAt
		}
		var next time.Time
		if fixed {
			// 从调度器下一次触发直接跳到目标日，避免逐秒遍历之前的日期。
			next = anchor.In(after.Location())
			if !next.After(after) {
				next = after.Add(interval.Delay - after.Sub(next)%interval.Delay)
			}
		} else {
			next = schedule.Next(after)
		}
		if next.IsZero() {
			b.issue(taskID, kind, "invalidSchedule")
			return
		}
		if !next.Before(b.bounds[len(b.Dates)]) {
			return
		}
		if !next.Before(b.bounds[i+1]) {
			continue
		}
		if len(b.cursors) == calendarEventLimit {
			b.issue(taskID, kind, "limit")
			return
		}
		b.cursors = append(b.cursors, calendarCursor{
			taskID: taskID, kind: kind, schedule: schedule, windows: parsed, next: next, end: b.bounds[i+1],
		})
	}
}
