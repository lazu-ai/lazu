package common

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/smtp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/resend/resend-go/v3"
)

var (
	htmlHiddenBlockRe = regexp.MustCompile(`(?is)<(head|style|script)\b[^>]*>.*?</(head|style|script)>`)
	htmlBlockBreakRe  = regexp.MustCompile(`(?i)</?(?:p|div|tr|li|h[1-6]|br|table|section|article)\b[^>]*>`)
	htmlCellGapRe     = regexp.MustCompile(`(?i)</t[dh]\s*>`)
	htmlAnyTagRe      = regexp.MustCompile(`<[^>]+>`)
	htmlMultiSpaceRe  = regexp.MustCompile(`[ \t\f\v]+`)
	htmlMultiBlankRe  = regexp.MustCompile(`\n{3,}`)
)

// htmlToPlainText extracts a readable text/plain companion from rendered HTML
// mail so OS OTP extractors and plain-text mail clients read the same message.
func htmlToPlainText(content string) string {
	cleaned := htmlHiddenBlockRe.ReplaceAllString(content, "")
	cleaned = htmlCellGapRe.ReplaceAllString(cleaned, " ")
	cleaned = htmlBlockBreakRe.ReplaceAllString(cleaned, "\n")
	cleaned = htmlAnyTagRe.ReplaceAllString(cleaned, "")
	cleaned = html.UnescapeString(cleaned)
	lines := strings.Split(cleaned, "\n")
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(htmlMultiSpaceRe.ReplaceAllString(line, " "))
		if trimmed == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		out = append(out, trimmed)
	}
	return strings.TrimSpace(htmlMultiBlankRe.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}

func generateMessageID(from string) (string, error) {
	split := strings.Split(strings.TrimSpace(from), "@")
	if len(split) != 2 || split[0] == "" || split[1] == "" {
		return "", fmt.Errorf("invalid SMTP account")
	}
	domain := split[1]
	return fmt.Sprintf("<%d.%s@%s>", time.Now().UnixNano(), GetRandomString(12), domain), nil
}

func buildSMTPMessage(receiver, displayName, smtpFrom, encodedSubject, date, messageID string, headers map[string]string, htmlContent string) []byte {
	extraHeaders := ""
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		value := strings.NewReplacer("\r", "", "\n", "").Replace(headers[name])
		extraHeaders += name + ": " + value + "\r\n"
	}
	boundary := "lazu-" + GetRandomString(18)
	plain := htmlToPlainText(htmlContent)
	return []byte(fmt.Sprintf("To: %s\r\n"+
		"From: %s <%s>\r\n"+
		"Subject: %s\r\n"+
		"Date: %s\r\n"+
		"Message-ID: %s\r\n"+
		"MIME-Version: 1.0\r\n"+
		"%s"+
		"Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n"+
		"--%s\r\n"+
		"Content-Type: text/plain; charset=UTF-8\r\n"+
		"Content-Transfer-Encoding: 8bit\r\n\r\n"+
		"%s\r\n\r\n"+
		"--%s\r\n"+
		"Content-Type: text/html; charset=UTF-8\r\n"+
		"Content-Transfer-Encoding: 8bit\r\n\r\n"+
		"%s\r\n\r\n"+
		"--%s--\r\n",
		receiver, displayName, smtpFrom, encodedSubject, date, messageID, extraHeaders,
		boundary, boundary, plain, boundary, htmlContent, boundary))
}

// EmailAttachment represents an email attachment
type EmailAttachment struct {
	Filename string
	Content  []byte
}

// Mail kinds recorded in the delivery archive (运营 › 邮件 › 发送记录).
const (
	MailKindWeeklyDigest  = "weekly_digest"
	MailKindMonthlyDigest = "monthly_digest"
	MailKindPayment       = "payment"
	MailKindBalance       = "balance"
	MailKindKeyUsage      = "key_usage"
	MailKindNotice        = "notice"
	MailKindAuth          = "auth"
	MailKindTeam          = "team"
	MailKindOps           = "ops"
	MailKindCopy          = "copy"
	MailKindOther         = "other"
)

// MailMeta describes a mail for the delivery archive and the transport.
type MailMeta struct {
	Kind   string
	UserID int
	// ReplyTo sends replies to someone other than the sender (a support
	// report's author).
	ReplyTo string
	// DeliveryID is set when the caller already claimed an archive row
	// (usage digests); the recorder then updates that row instead of adding
	// one.
	DeliveryID uint64
	Template   string
	Lang       string
	Period     string
	// Sensitive mail carries a credential (sign-in code, reset or invite
	// link). The archive keeps delivery metadata and a fixed subject.
	Sensitive bool
	Headers   map[string]string
	// AlertText is the plain-text body chat sinks receive for an ops mail.
	// Empty sends the subject alone.
	AlertText string
	// NotAnAlert keeps an ops mail away from chat sinks: the test mail checks
	// mail delivery, not the alert channels.
	NotAnAlert bool
	// RateLimitRetries is how many more times a send refused for the
	// transport's rate limit (not its quota) is tried, with backoff. Zero
	// tries once. The archive records only the final outcome.
	RateLimitRetries int
}

// MailRecord is what the archive receives after every send attempt.
type MailRecord struct {
	Meta       MailMeta
	Subject    string
	Receiver   string
	HTML       string
	ProviderID string
	Err        error
}

// MailRecorder archives every mail. The model package installs it at
// start-up; common cannot import model.
var MailRecorder func(MailRecord)

// SendMail sends one mail with its archive metadata and optional headers.
func SendMail(meta MailMeta, subject string, receiver string, content string) error {
	meta.Headers = withReplyTo(meta.Headers, meta.ReplyTo)
	providerID, err := mailTransport(subject, receiver, content, nil, meta.Headers)
	for attempt := 0; attempt < meta.RateLimitRetries && errors.Is(err, ErrMailRateLimited); attempt++ {
		mailRetrySleep(mailRetryDelay(attempt, err))
		providerID, err = mailTransport(subject, receiver, content, nil, meta.Headers)
	}
	if meta.Kind == "" {
		meta.Kind = MailKindOther
	}
	if meta.Kind == MailKindOps && !meta.NotAnAlert {
		PushOpsAlert(OpsAlert{Subject: subject, Text: meta.AlertText})
	}
	if recorder := MailRecorder; recorder != nil {
		recorder(MailRecord{Meta: meta, Subject: subject, Receiver: receiver, HTML: content, ProviderID: providerID, Err: err})
	}
	return err
}

// withReplyTo returns headers with Reply-To added, leaving the caller's map
// untouched. A value with a line break is dropped rather than sent.
func withReplyTo(headers map[string]string, replyTo string) map[string]string {
	replyTo = strings.TrimSpace(replyTo)
	if replyTo == "" || strings.ContainsAny(replyTo, "\r\n") {
		return headers
	}
	out := make(map[string]string, len(headers)+1)
	for k, v := range headers {
		out[k] = v
	}
	out["Reply-To"] = replyTo
	return out
}

// EmailTransportConfigured reports whether identity mail has a usable
// delivery path. It intentionally checks the same required values as
// SendEmailWithAttachment instead of treating a partially filled SMTP form as
// available.
func EmailTransportConfigured() bool {
	if strings.TrimSpace(AppConfig.Resend.APIKey) != "" {
		return true
	}
	return strings.TrimSpace(SMTPServer) != "" &&
		strings.TrimSpace(SMTPAccount) != "" &&
		strings.TrimSpace(SMTPToken) != ""
}

// mailTransport is the one call that hands a mail to the transport; tests
// replace it.
var mailTransport = sendEmail

func sendEmail(subject string, receiver string, content string, attachments []EmailAttachment, headers map[string]string) (string, error) {
	// Prefer the Resend API
	if AppConfig.Resend.APIKey != "" {
		providerID, err := sendEmailViaResend(subject, receiver, content, attachments, headers)
		return providerID, classifyMailError(err)
	}
	// Fall back to SMTP (attachments not supported for SMTP fallback)
	return "", classifyMailError(sendEmailViaSMTP(subject, receiver, content, headers))
}

// ResendEmailStatus reads the last delivery event Resend recorded for a mail
// ("delivered", "bounced", "complained", "delivery_delayed" …).
func ResendEmailStatus(providerID string) (string, error) {
	if AppConfig.Resend.APIKey == "" || providerID == "" {
		return "", fmt.Errorf("resend is not configured")
	}
	email, err := resend.NewClient(AppConfig.Resend.APIKey).Emails.Get(providerID)
	if err != nil {
		return "", err
	}
	return email.LastEvent, nil
}

func sendEmailViaResend(subject string, receiver string, content string, attachments []EmailAttachment, headers map[string]string) (string, error) {
	client := resend.NewClient(AppConfig.Resend.APIKey)

	// Supports multiple recipients (semicolon-separated)
	recipients := strings.Split(receiver, ";")
	for i, r := range recipients {
		recipients[i] = strings.TrimSpace(r)
	}

	from := AppConfig.Resend.From
	if from == "" {
		from = fmt.Sprintf("%s <noreply@%s>", SystemName, SiteHost())
	}

	params := &resend.SendEmailRequest{
		From:    from,
		To:      recipients,
		Subject: subject,
		Html:    content,
		Text:    htmlToPlainText(content),
	}

	// Add attachments if any
	if len(attachments) > 0 {
		var resendAttachments []*resend.Attachment
		for _, att := range attachments {
			resendAttachments = append(resendAttachments, &resend.Attachment{
				Filename: att.Filename,
				Content:  att.Content,
			})
		}
		params.Attachments = resendAttachments
	}
	if len(headers) > 0 {
		// Resend takes Reply-To as a field of its own.
		rest := make(map[string]string, len(headers))
		for k, v := range headers {
			if strings.EqualFold(k, "Reply-To") {
				params.ReplyTo = v
				continue
			}
			rest[k] = v
		}
		if len(rest) > 0 {
			params.Headers = rest
		}
	}

	sent, err := client.Emails.Send(params)
	if err != nil {
		SysError(fmt.Sprintf("Resend failed to send email to %s: %v", receiver, err))
		return "", fmt.Errorf("Resend API error: %w", err)
	}
	if sent == nil {
		return "", nil
	}
	return sent.Id, nil
}

func sendEmailViaSMTP(subject string, receiver string, content string, headers map[string]string) error {
	// Snapshot configuration once. In particular, the compatibility fallback
	// must remain local: auth notifications are sent from goroutines, so lazily
	// assigning SMTPFrom here races with other deliveries and test cleanup.
	smtpFrom := strings.TrimSpace(SMTPFrom)
	smtpAccount := strings.TrimSpace(SMTPAccount)
	smtpToken := SMTPToken
	smtpServer := strings.TrimSpace(SMTPServer)
	smtpPort := SMTPPort
	smtpSSLEnabled := SMTPSSLEnabled
	if smtpFrom == "" {
		smtpFrom = smtpAccount
	}
	displayName := SystemName
	if AppConfig.SMTP.FromName != "" {
		displayName = AppConfig.SMTP.FromName
	}
	id, err2 := generateMessageID(smtpFrom)
	if err2 != nil {
		return err2
	}
	if smtpServer == "" && smtpAccount == "" {
		return fmt.Errorf("email service not configured (Resend or SMTP)")
	}
	encodedSubject := fmt.Sprintf("=?UTF-8?B?%s?=", base64.StdEncoding.EncodeToString([]byte(subject)))
	mail := buildSMTPMessage(receiver, displayName, smtpFrom, encodedSubject, time.Now().Format(time.RFC1123Z), id, headers, content)
	auth := smtp.PlainAuth("", smtpAccount, smtpToken, smtpServer)
	addr := fmt.Sprintf("%s:%d", smtpServer, smtpPort)
	to := strings.Split(receiver, ";")
	var err error

	tlsConfig := &tls.Config{
		ServerName: smtpServer,
	}

	if smtpPort == 465 || smtpSSLEnabled {
		// Port 465: implicit TLS (direct TLS connection)
		conn, err := tls.Dial("tcp", addr, tlsConfig)
		if err != nil {
			return fmt.Errorf("TLS dial failed: %w", err)
		}
		client, err := smtp.NewClient(conn, smtpServer)
		if err != nil {
			return fmt.Errorf("SMTP client creation failed: %w", err)
		}
		defer client.Close()
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP auth failed: %w", err)
		}
		if err = client.Mail(smtpFrom); err != nil {
			return fmt.Errorf("SMTP MAIL command failed: %w", err)
		}
		receiverEmails := strings.Split(receiver, ";")
		for _, rcpt := range receiverEmails {
			if err = client.Rcpt(rcpt); err != nil {
				return fmt.Errorf("SMTP RCPT command failed: %w", err)
			}
		}
		w, err := client.Data()
		if err != nil {
			return fmt.Errorf("SMTP DATA command failed: %w", err)
		}
		_, err = w.Write(mail)
		if err != nil {
			return fmt.Errorf("SMTP write failed: %w", err)
		}
		err = w.Close()
		if err != nil {
			return fmt.Errorf("SMTP close failed: %w", err)
		}
	} else if smtpPort == 587 {
		// Port 587: STARTTLS (plaintext first, then upgrade to TLS)
		client, err := smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("SMTP dial failed: %w", err)
		}
		defer client.Close()
		// EHLO
		if err = client.Hello("localhost"); err != nil {
			return fmt.Errorf("SMTP HELLO failed: %w", err)
		}
		// STARTTLS
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("SMTP STARTTLS failed: %w", err)
			}
		}
		// Auth
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP auth failed: %w", err)
		}
		if err = client.Mail(smtpFrom); err != nil {
			return fmt.Errorf("SMTP MAIL command failed: %w", err)
		}
		receiverEmails := strings.Split(receiver, ";")
		for _, rcpt := range receiverEmails {
			if err = client.Rcpt(rcpt); err != nil {
				return fmt.Errorf("SMTP RCPT command failed: %w", err)
			}
		}
		w, err := client.Data()
		if err != nil {
			return fmt.Errorf("SMTP DATA command failed: %w", err)
		}
		_, err = w.Write(mail)
		if err != nil {
			return fmt.Errorf("SMTP write failed: %w", err)
		}
		err = w.Close()
		if err != nil {
			return fmt.Errorf("SMTP close failed: %w", err)
		}
	} else if isOutlookServer(smtpAccount) || slices.Contains(EmailLoginAuthServerList, smtpServer) {
		auth = LoginAuth(smtpAccount, smtpToken)
		err = smtp.SendMail(addr, auth, smtpFrom, to, mail)
	} else {
		err = smtp.SendMail(addr, auth, smtpFrom, to, mail)
	}
	if err != nil {
		SysError(fmt.Sprintf("failed to send email to %s: %v", receiver, err))
	}
	return err
}

type outlookAuth struct {
	username, password string
}

func LoginAuth(username, password string) smtp.Auth {
	return &outlookAuth{username, password}
}

func (a *outlookAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", []byte{}, nil
}

func (a *outlookAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if more {
		switch string(fromServer) {
		case "Username:":
			return []byte(a.username), nil
		case "Password:":
			return []byte(a.password), nil
		default:
			return nil, errors.New("unknown fromServer")
		}
	}
	return nil, nil
}

func isOutlookServer(server string) bool {
	// 兼容多地区的outlook邮箱和ofb邮箱
	// 其实应该加一个Option来区分是否用LOGIN的方式登录
	// 先临时兼容一下
	return strings.Contains(server, "outlook") || strings.Contains(server, "onmicrosoft")
}
