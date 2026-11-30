package common

import (
	"strings"
	"sync"
	"testing"
)

func TestEmailTransportConfiguredRequiresACompleteTransport(t *testing.T) {
	previousResend := AppConfig.Resend.APIKey
	previousServer := SMTPServer
	previousAccount := SMTPAccount
	previousToken := SMTPToken
	AppConfig.Resend.APIKey = ""
	SMTPServer = ""
	SMTPAccount = ""
	SMTPToken = ""
	t.Cleanup(func() {
		AppConfig.Resend.APIKey = previousResend
		SMTPServer = previousServer
		SMTPAccount = previousAccount
		SMTPToken = previousToken
	})

	if EmailTransportConfigured() {
		t.Fatal("an empty mail configuration must not be advertised as available")
	}
	SMTPServer = "smtp.example.com"
	SMTPAccount = "mailer@example.com"
	if EmailTransportConfigured() {
		t.Fatal("SMTP without a token is incomplete")
	}
	SMTPToken = "secret"
	if !EmailTransportConfigured() {
		t.Fatal("a complete SMTP configuration should be available")
	}
	SMTPToken = ""
	AppConfig.Resend.APIKey = "resend-key"
	if !EmailTransportConfigured() {
		t.Fatal("a Resend key should make the transport available")
	}
}

func TestSMTPFromFallbackIsLocalAndConcurrentSafe(t *testing.T) {
	previousFrom := SMTPFrom
	previousAccount := SMTPAccount
	previousServer := SMTPServer
	SMTPFrom = ""
	SMTPAccount = "not-an-email"
	SMTPServer = "smtp.invalid"
	t.Cleanup(func() {
		SMTPFrom = previousFrom
		SMTPAccount = previousAccount
		SMTPServer = previousServer
	})

	const workers = 16
	errors := make(chan error, workers)
	var wait sync.WaitGroup
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			errors <- sendEmailViaSMTP("subject", "receiver@example.com", "content", nil)
		}()
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		if err == nil || !strings.Contains(err.Error(), "invalid SMTP account") {
			t.Fatalf("expected local sender validation error, got %v", err)
		}
	}
	if SMTPFrom != "" {
		t.Fatalf("SMTP fallback mutated global SMTPFrom to %q", SMTPFrom)
	}
}

func TestBuildSMTPMessageIncludesMultipartPlainAndHTML(t *testing.T) {
	htmlBody := `<html><head><style>body{color:red}</style></head><body><span>Your code is 482913.</span><p>Enter this code:</p><table><tr><td>482913</td></tr></table></body></html>`
	raw := string(buildSMTPMessage(
		"user@example.com",
		"Lazu",
		"noreply@lazu.ai",
		"=?UTF-8?B?VGVzdA==?=",
		"Mon, 30 Nov 2026 00:00:00 +0000",
		"<id@lazu.ai>",
		map[string]string{"X-Test": "1"},
		htmlBody,
	))
	for _, want := range []string{
		"MIME-Version: 1.0\r\n",
		"Content-Type: multipart/alternative; boundary=\"lazu-",
		"Content-Type: text/plain; charset=UTF-8\r\n",
		"Content-Type: text/html; charset=UTF-8\r\n",
		"Your code is 482913.",
		"X-Test: 1\r\n",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("SMTP message missing %q:\n%s", want, raw)
		}
	}
	if strings.Contains(htmlToPlainText(htmlBody), "color:red") {
		t.Fatalf("plain text must strip <style> blocks: %q", htmlToPlainText(htmlBody))
	}
}
