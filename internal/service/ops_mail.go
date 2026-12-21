package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/setting/email_setting"
	// Registers the Telegram ops-alert sink in every process that sends
	// ops mail (the API and the jobs worker both link this package).
	_ "github.com/lazu-ai/lazu/internal/telegram"
)

// opsMailRecipient is where operational alerts go: ADMIN_EMAIL, or the root
// account's address when no admin address is configured.
func opsMailRecipient() string {
	if email := strings.TrimSpace(email_setting.GetEmailSetting().AdminEmail); email != "" {
		return email
	}
	if model.CoreDB() == nil {
		return ""
	}
	return strings.TrimSpace(model.GetRootUser().Email)
}

// SendOpsMail renders an ops-tier alert and mails it to the operator. The
// subject carries the [Lazu ops] prefix so operators can filter on it.
//
// Chat sinks (common.RegisterOpsAlertSink) receive the alert as plain text
// whether or not a mail recipient exists.
func SendOpsMail(subject string, mail common.Mail) error {
	subject = "[Lazu ops] " + subject
	text := common.MailAlertText(mail)
	receiver := opsMailRecipient()
	if receiver == "" {
		common.SysError("ops mail not sent, no admin email or root email: " + subject)
		common.PushOpsAlert(common.OpsAlert{Subject: subject, Text: text})
		return nil
	}
	mail.Tier = common.MailOps
	body, err := common.RenderMail(mail)
	if err != nil {
		return fmt.Errorf("render ops mail: %w", err)
	}
	return common.SendMail(common.MailMeta{Kind: common.MailKindOps, AlertText: text}, subject, receiver, body)
}

const JobLeasePrefix = "lazu:jobs:lease:"

// ClaimJobLease persists cadence/cooldown state across short-lived
// run-once containers. Jobs require Redis for this coordination; when
// it is unavailable we fail closed instead of repeating provider calls or
// operator notifications on every cron delivery.
func ClaimJobLease(ctx context.Context, name string, ttl time.Duration) (bool, error) {
	if !common.RedisEnabled || common.RDB == nil {
		return false, errors.New("task coordination requires Redis")
	}
	return common.RDB.SetNX(
		ctx,
		JobLeasePrefix+name,
		time.Now().UTC().Format(time.RFC3339Nano),
		ttl,
	).Result()
}

func SendLeasedOpsMail(ctx context.Context, lease string, ttl time.Duration, subject string, mail common.Mail) error {
	acquired, err := ClaimJobLease(ctx, lease, ttl)
	if err != nil || !acquired {
		return err
	}
	if err := SendOpsMail(subject, mail); err != nil {
		_ = common.RDB.Del(ctx, JobLeasePrefix+lease).Err()
		return err
	}
	return nil
}
