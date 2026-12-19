package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type EmailNotifier struct{}

func NewEmailNotifier() *EmailNotifier             { return &EmailNotifier{} }
func (n *EmailNotifier) Type() string              { return "email" }
func (n *EmailNotifier) SensitiveFields() []string { return []string{"password"} }

func (n *EmailNotifier) Validate(config map[string]any) error {
	host := strings.TrimSpace(asString(config["host"]))
	port := asInt(config["port"])
	from := strings.TrimSpace(asString(config["from"]))
	to := strings.TrimSpace(asString(config["to"]))
	if host == "" || port <= 0 || port > 65535 || from == "" || len(splitCommaValues(to)) == 0 {
		return fmt.Errorf("email host/port/from/to are required")
	}
	return nil
}

func (n *EmailNotifier) Send(ctx context.Context, config map[string]any, message Message) error {
	if err := n.Validate(config); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	host := asString(config["host"])
	port := asInt(config["port"])
	address := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	return sendSMTP(ctx, conn, config, message)
}

func sendSMTP(ctx context.Context, conn net.Conn, config map[string]any, message Message) (err error) {
	// DialContext 只控制建立连接。连接建立后仍需中断 TLS 握手、服务端问候和 DATA 等待。
	closed := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() { closed <- conn.Close() })
	defer func() {
		var closeErr error
		if !stop() {
			closeErr = <-closed
			if err != nil {
				err = errors.Join(ctx.Err(), err)
			}
		} else if err != nil {
			// Quit 成功时已关闭连接，NewClient 读问候失败也可能已关闭。
			closeErr = conn.Close()
		}
		if closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			err = errors.Join(err, closeErr)
		}
	}()

	host := asString(config["host"])
	tlsConfig := &tls.Config{ServerName: host}
	transport := conn
	implicitTLS := asInt(config["port"]) == 465
	if implicitTLS {
		secure := tls.Client(conn, tlsConfig)
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("smtp tls handshake: %w", err)
		}
		transport = secure
	}
	client, err := smtp.NewClient(transport, host)
	if err != nil {
		return fmt.Errorf("smtp greeting: %w", err)
	}
	if err := client.Hello("localhost"); err != nil {
		return fmt.Errorf("smtp hello: %w", err)
	}
	if ok, _ := client.Extension("STARTTLS"); !implicitTLS && ok {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if username := asString(config["username"]); username != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return errors.New("smtp server does not support AUTH")
		}
		if err := client.Auth(smtp.PlainAuth("", username, asString(config["password"]), host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	from := asString(config["from"])
	recipients := splitCommaValues(asString(config["to"]))
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("smtp from: %w", err)
	}
	for _, to := range recipients {
		if err := client.Rcpt(to); err != nil {
			return fmt.Errorf("smtp recipient: %w", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := writer.Write(buildRawMessage(from, recipients, message)); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("smtp finish data: %w", err)
	}
	return client.Quit()
}

// buildRawMessage 构造 RFC 5322 邮件原文。所有头部值都会剔除 CR/LF，
// 防止 SMTP 头注入：备份任务名等用户可控内容会进入 Subject，若包含
// 换行符可被用来注入额外头部（如 Bcc）或伪造正文。正文本身不做处理，
// 允许包含换行。
func buildRawMessage(from string, toList []string, message Message) []byte {
	sanitizedTo := make([]string, 0, len(toList))
	for _, addr := range toList {
		if s := sanitizeHeaderValue(addr); s != "" {
			sanitizedTo = append(sanitizedTo, s)
		}
	}
	headers := []string{
		"From: " + sanitizeHeaderValue(from),
		"To: " + strings.Join(sanitizedTo, ", "),
		"Subject: " + sanitizeHeaderValue(message.Title),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		message.Body,
	}
	return []byte(strings.Join(headers, "\r\n"))
}

// sanitizeHeaderValue 移除头部值中的 CR 与 LF，消除头注入向量。
func sanitizeHeaderValue(value string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(value))
}
