package backup

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MaintenanceWindow 描述一个允许执行备份的时段。
// 格式语义：
//   - Days 为 "0..6" 的字符串集合（0=周日，6=周六）；空 = 每天
//   - StartMinutes / EndMinutes 为"午夜起计算的分钟数"，0 ≤ v < 1440
//   - 跨午夜窗口：Start > End 表示跨夜（如 22:00-06:00）
//
// 多个窗口是 OR 语义：只要 now 落入任一窗口即允许执行。
type MaintenanceWindow struct {
	Days         map[int]bool
	StartMinutes int
	EndMinutes   int
}

// ParseMaintenanceWindows 解析已保存的窗口，例如 days=mon|tue,time=22:00-06:00。
// 多段用分号隔开，星期按实际触发日判断。兼容历史输入，新配置先用 ValidateMaintenanceWindows 校验。
func ParseMaintenanceWindows(value string) []MaintenanceWindow {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil
	}
	segments := strings.Split(v, ";")
	var windows []MaintenanceWindow
	for _, segment := range segments {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		window, ok := parseSingleWindow(segment, false)
		if !ok {
			continue
		}
		windows = append(windows, window)
	}
	return windows
}

func parseSingleWindow(segment string, strict bool) (MaintenanceWindow, bool) {
	// "days=xxx,time=HH:MM-HH:MM" 或 "time=..."
	fields := strings.Split(segment, ",")
	days := map[int]bool{}
	var timeExpr string
	var hasTime, hasDays bool
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		if strings.HasPrefix(field, "days=") {
			if strict && hasDays {
				return MaintenanceWindow{}, false
			}
			hasDays = true
			daysPart := strings.TrimPrefix(field, "days=")
			for _, day := range strings.Split(daysPart, "|") {
				if idx := parseDayToken(strings.TrimSpace(day)); idx >= 0 {
					days[idx] = true
				} else if strict {
					return MaintenanceWindow{}, false
				}
			}
		} else if strings.HasPrefix(field, "time=") {
			if strict && hasTime {
				return MaintenanceWindow{}, false
			}
			hasTime = true
			timeExpr = strings.TrimPrefix(field, "time=")
		} else if strict {
			return MaintenanceWindow{}, false
		}
	}
	start, end, ok := parseTimeRange(strings.TrimSpace(timeExpr))
	if !ok || (strict && start == end) {
		return MaintenanceWindow{}, false
	}
	return MaintenanceWindow{Days: days, StartMinutes: start, EndMinutes: end}, true
}

var dayTokens = map[string]int{
	"sun": 0, "sunday": 0, "0": 0,
	"mon": 1, "monday": 1, "1": 1,
	"tue": 2, "tuesday": 2, "2": 2,
	"wed": 3, "wednesday": 3, "3": 3,
	"thu": 4, "thursday": 4, "4": 4,
	"fri": 5, "friday": 5, "5": 5,
	"sat": 6, "saturday": 6, "6": 6,
}

func parseDayToken(value string) int {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return -1
	}
	if idx, ok := dayTokens[v]; ok {
		return idx
	}
	return -1
}

// parseTimeRange 解析 "HH:MM-HH:MM"，返回起止分钟数。
func parseTimeRange(value string) (int, int, bool) {
	parts := strings.SplitN(value, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	start, ok := parseHHMM(parts[0])
	if !ok {
		return 0, 0, false
	}
	end, ok := parseHHMM(parts[1])
	if !ok {
		return 0, 0, false
	}
	return start, end, true
}

func parseHHMM(value string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || h < 0 || h > 23 {
		return 0, false
	}
	m, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// IsWithinWindow 判断 t 是否落入任一窗口。windows 为空或 nil 时总是返回 true（不限制）。
func IsWithinWindow(t time.Time, windows []MaintenanceWindow) bool {
	if len(windows) == 0 {
		return true
	}
	minutes := t.Hour()*60 + t.Minute()
	weekday := int(t.Weekday())
	for _, w := range windows {
		if len(w.Days) > 0 && !w.Days[weekday] {
			continue
		}
		if w.StartMinutes == w.EndMinutes {
			continue
		}
		if w.StartMinutes < w.EndMinutes {
			// 同日窗口
			if minutes >= w.StartMinutes && minutes < w.EndMinutes {
				return true
			}
		} else {
			// 跨午夜：[start, 1440) ∪ [0, end)
			if minutes >= w.StartMinutes || minutes < w.EndMinutes {
				return true
			}
		}
	}
	return false
}

// ValidateMaintenanceWindows 用户输入合法性校验（返回人可读的错误）。
func ValidateMaintenanceWindows(value string) error {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil
	}
	segments := strings.Split(v, ";")
	validWindows := 0
	for _, segment := range segments {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		if _, ok := parseSingleWindow(segment, true); !ok {
			return fmt.Errorf("维护窗口 %q 无效，请使用 time=22:00-06:00 或 days=sat|sun,time=01:00-05:00，起止时间不能相同", segment)
		}
		validWindows++
	}
	if validWindows == 0 {
		return fmt.Errorf("请至少填写一个维护窗口，或留空表示不限制")
	}
	return nil
}
