package backup

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// TaskCronParser 供调度器、任务校验和预览共用，支持五段、含秒的六段和命名表达式。
type TaskCronParser struct{}

var taskCronParser = cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

func (TaskCronParser) Parse(expr string) (cron.Schedule, error) {
	spec := strings.TrimSpace(expr)
	body := spec
	if strings.HasPrefix(spec, "TZ=") || strings.HasPrefix(spec, "CRON_TZ=") {
		// robfig/cron v3.0.1 需要时区和表达式之间有空格。
		prefix, rest, ok := strings.Cut(spec, " ")
		if !ok || strings.HasSuffix(prefix, "=") || strings.TrimSpace(rest) == "" {
			return nil, fmt.Errorf("时区后需要提供 Cron 表达式")
		}
		body = strings.TrimSpace(rest)
	}
	if duration, ok := strings.CutPrefix(body, "@every "); ok {
		d, err := time.ParseDuration(duration)
		if err != nil || d < time.Second || d%time.Second != 0 {
			return nil, fmt.Errorf("@every 需要至少 1 秒的整秒间隔")
		}
	}
	return taskCronParser.Parse(spec)
}
