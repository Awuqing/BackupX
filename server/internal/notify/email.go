package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type EmailNotifier struct{}

func NewEmailNotifier() *EmailNotifier             { return &EmailNotifier{} }
func (n *EmailNotifier) Type() string              { return "email" }
func (n *EmailNotifier) SensitiveFields() []string { return []string{"password"} }

type smtpSettings struct {
	host       string
	port       int
	username   string
	password   string
	from       *mail.Address
	recipients []*mail.Address
}

// 信封和信头使用同一组经解析的裸邮箱，配置中不接受额外地址、显示名和控制字符。
func parseSMTPSettings(config map[string]any) (smtpSettings, error) {
	settings := smtpSettings{
		host: asString(config["host"]), port: asInt(config["port"]),
		username: asString(config["username"]), password: asString(config["password"]),
	}
	if settings.host == "" || settings.port <= 0 || settings.port > 65535 {
		return smtpSettings{}, errors.New("email host and valid port are required")
	}
	from, _ := config["from"].(string)
	to, _ := config["to"].(string)
	if strings.IndexFunc(from, unicode.IsControl) >= 0 || strings.IndexFunc(to, unicode.IsControl) >= 0 {
		return smtpSettings{}, errors.New("control character in email address")
	}
	parse := func(value string) (*mail.Address, error) {
		addr, err := mail.ParseAddress(value)
		if err != nil || addr.Address != value || sanitizeHeaderValue(value) != value || len(value) > 254 {
			return nil, errors.New("expected a single email address")
		}
		return addr, nil
	}
	var err error
	settings.from, err = parse(strings.TrimSpace(from))
	if err != nil {
		return smtpSettings{}, fmt.Errorf("smtp sender: %w", err)
	}
	for _, value := range splitCommaValues(to) {
		address, err := parse(value)
		if err != nil {
			return smtpSettings{}, fmt.Errorf("smtp recipient: %w", err)
		}
		settings.recipients = append(settings.recipients, address)
	}
	if len(settings.recipients) == 0 {
		return smtpSettings{}, errors.New("email recipient is required")
	}
	return settings, nil
}

func (n *EmailNotifier) Validate(config map[string]any) error {
	_, err := parseSMTPSettings(config)
	return err
}

func (n *EmailNotifier) Send(ctx context.Context, config map[string]any, message Message) error {
	settings, err := parseSMTPSettings(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	address := net.JoinHostPort(settings.host, strconv.Itoa(settings.port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	return sendSMTP(ctx, conn, settings, message)
}

func sendSMTP(ctx context.Context, conn net.Conn, settings smtpSettings, message Message) (err error) {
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

	host := settings.host
	tlsConfig := &tls.Config{ServerName: host}
	transport := conn
	implicitTLS := settings.port == 465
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
	if username := settings.username; username != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return errors.New("smtp server does not support AUTH")
		}
		if err := client.Auth(smtp.PlainAuth("", username, settings.password, host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(settings.from.Address); err != nil {
		return fmt.Errorf("smtp from: %w", err)
	}
	for _, to := range settings.recipients {
		if err := client.Rcpt(to.Address); err != nil {
			return fmt.Errorf("smtp recipient: %w", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := writer.Write(settings.buildRawMessage(message)); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("smtp finish data: %w", err)
	}
	return client.Quit()
}

// 标题按 RFC 2047 编码，正文独立采用 MIME Base64，每行不超过 76 个字符。
func (s smtpSettings) buildRawMessage(message Message) []byte {
	subject := mime.BEncoding.Encode("UTF-8", sanitizeHeaderValue(message.Title))
	// SMTP 信封使用裸地址。信头由 net/mail 独立序列化，禁止配置片段成为信头语法。
	recipients := make([]string, 0, len(s.recipients))
	for _, address := range s.recipients {
		recipients = append(recipients, sanitizeHeaderValue(address.String()))
	}
	headers := []string{
		"From: " + sanitizeHeaderValue(s.from.String()),
		"To: " + strings.Join(recipients, ",\r\n "),
		"Subject: " + strings.ReplaceAll(subject, "?= =?", "?=\r\n =?"),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: base64",
		"", "",
	}
	var raw bytes.Buffer
	raw.WriteString(strings.Join(headers, "\r\n"))
	body := base64.StdEncoding.EncodeToString([]byte(message.Body))
	for len(body) > 0 {
		size := min(76, len(body))
		raw.WriteString(body[:size])
		raw.WriteString("\r\n")
		body = body[size:]
	}
	return raw.Bytes()
}

func sanitizeHeaderValue(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, strings.TrimSpace(value))
}
