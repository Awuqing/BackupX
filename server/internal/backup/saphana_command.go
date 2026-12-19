package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
)

// -optionsfile 每行表示一项设置。换行会改变命令的含义。
func ValidateHANAPassword(password string) error {
	if strings.ContainsAny(password, "\r\n\x00") {
		return errors.New("SAP HANA 客户端密码不能包含换行符或空字符")
	}
	return nil
}

// 早期客户端遇到未知参数也可能返回零退出码，恢复前必须先核对选项。
func (r *SAPHANARunner) checkClient(ctx context.Context) error {
	var help strings.Builder
	err := r.executor.Run(ctx, "hdbsql", []string{"-h2"}, CommandOptions{Stdout: &help, Stderr: &help})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || !strings.Contains(help.String(), "-stdin") || !strings.Contains(help.String(), "-optionsfile") {
		return errors.New("hdbsql -h2 未报告所需登录选项，请安装 SAP HANA Client 2.5 或更高版本")
	}
	return nil
}

// HANA Client 2.5 起支持从标准输入或选项文件读取参数。
// 不在日志里回显客户端输出，参数解析失败可能带出用户输入。
func (r *SAPHANARunner) runHdbsql(ctx context.Context, db DatabaseSpec, port int, database, sql, dir string, maxAttempts int, writer LogWriter) error {
	if err := ValidateHANAPassword(db.Password); err != nil {
		return err
	}
	if err := r.checkClient(ctx); err != nil {
		return err
	}
	args := []string{"-n", fmt.Sprintf("%s:%d", db.Host, port), "-u", db.User, "-d", database, "-x"}
	run := func(args []string, input string) error {
		args = append(args, sql)
		for attempt := 1; ; attempt++ {
			if attempt > 1 {
				backoff := time.Duration(attempt*attempt) * 5 * time.Second
				writer.WriteLine(fmt.Sprintf("hdbsql 第 %d 次尝试前等待 %s", attempt, backoff))
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(backoff):
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			opts := CommandOptions{Stdin: strings.NewReader(input), Stdout: io.Discard, Stderr: io.Discard}
			if err := r.executor.Run(ctx, "hdbsql", args, opts); err == nil {
				return nil
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			writer.WriteLine(fmt.Sprintf("hdbsql 执行失败（第 %d/%d 次）", attempt, maxAttempts))
			if attempt >= maxAttempts {
				return errors.New("hdbsql 执行失败，请检查 HANA Client 版本（2.5+）、连接、权限和数据库状态")
			}
		}
	}
	if db.Password == "" {
		return run(args, "")
	}
	line := "-p " + db.Password + "\n"
	if strings.IndexFunc(db.Password, unicode.IsSpace) >= 0 || strings.ContainsAny(db.Password, "\\\"'") || strings.HasPrefix(db.Password, "-") {
		return withPrivateOptions(dir, "backupx-hana-*.opts", []byte(line), func(path string) error {
			return run(append(args, "-optionsfile", path), "")
		})
	}
	return run(append(args, "-stdin"), line)
}
