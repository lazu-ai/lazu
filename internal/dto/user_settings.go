package dto

// TextCapacity belongs to the paying account. It is never part of the
// self-service preferences JSON. Zero overrides inherit the gateway defaults.
type TextCapacity struct {
	RPM              int   `json:"rpm" gorm:"column:rpm;not null;default:0"`
	Concurrency      int   `json:"concurrency" gorm:"column:concurrency;not null;default:0"`
	BoostRPM         int   `json:"boost_rpm" gorm:"column:boost_rpm;not null;default:0"`
	BoostConcurrency int   `json:"boost_concurrency" gorm:"column:boost_concurrency;not null;default:0"`
	BoostUntil       int64 `json:"boost_until" gorm:"column:boost_until;not null;default:0"`
}

type TextLimits struct {
	RPM         int `json:"rpm"`
	Concurrency int `json:"concurrency"`
	Burst       int `json:"burst"`
}

func (p TextCapacity) Effective(now int64) TextLimits {
	rpm, concurrency := p.RPM, p.Concurrency
	if rpm == 0 {
		rpm = 1200
	}
	if concurrency == 0 {
		concurrency = 50
	}
	if p.BoostUntil > now {
		rpm = max(rpm, p.BoostRPM)
		concurrency = max(concurrency, p.BoostConcurrency)
	}
	// A low override must not give a fresh account a hundred free starts.
	return TextLimits{RPM: rpm, Concurrency: concurrency, Burst: min(100, rpm)}
}

func (p TextCapacity) Valid() bool {
	for _, v := range []int{p.RPM, p.Concurrency, p.BoostRPM, p.BoostConcurrency} {
		if v < 0 || v > 1_000_000 {
			return false
		}
	}
	// Use Unix seconds within the range representable in the console.
	return p.BoostUntil >= 0 && p.BoostUntil <= 253402300799 && (p.BoostUntil > 0) == (p.BoostRPM > 0 || p.BoostConcurrency > 0)
}

type UserSetting struct {
	NotifyType            string  `json:"notify_type,omitempty"`             // QuotaWarningType 额度预警类型
	QuotaWarningThreshold float64 `json:"quota_warning_threshold,omitempty"` // QuotaWarningThreshold 额度预警阈值
	WebhookUrl            string  `json:"webhook_url,omitempty"`             // WebhookUrl webhook地址
	WebhookSecret         string  `json:"webhook_secret,omitempty"`          // WebhookSecret webhook密钥
	NotificationEmail     string  `json:"notification_email,omitempty"`      // NotificationEmail 通知邮箱地址
	BarkUrl               string  `json:"bark_url,omitempty"`                // BarkUrl Bark推送URL
	GotifyUrl             string  `json:"gotify_url,omitempty"`              // GotifyUrl Gotify服务器地址
	GotifyToken           string  `json:"gotify_token,omitempty"`            // GotifyToken Gotify应用令牌
	GotifyPriority        int     `json:"gotify_priority"`                   // GotifyPriority Gotify消息优先级
	SidebarModules        string  `json:"sidebar_modules,omitempty"`         // SidebarModules 左侧边栏模块配置
	// OnboardingActive marks an account that has not finished first-run setup.
	// It is written when the account is created, so accounts that predate
	// onboarding are never nagged by it.
	OnboardingActive bool `json:"onboarding_active,omitempty"`
	// NeedsPassword is a compatibility projection of users.needs_password.
	// Credential code must use the dedicated column rather than persisting this
	// value in the general-purpose settings JSON.
	NeedsPassword bool `json:"needs_password,omitempty"`
	// Language is the console interface language the account last used
	// (en, zh, zh-TW, ja …). Mail to the account is written in it.
	Language string `json:"language,omitempty"`
	// Timezone is the account's IANA time zone. The console fills it from the
	// browser once; the settings page changes it. Usage digests cut their
	// periods and pick their send time in it.
	Timezone string `json:"timezone,omitempty"`
	// Mail the account turned off. Every one defaults to on, so the zero
	// value keeps sending.
	WeeklyDigestOff   bool `json:"weekly_digest_off,omitempty"`
	MonthlyDigestOff  bool `json:"monthly_digest_off,omitempty"`
	ProductUpdatesOff bool `json:"product_updates_off,omitempty"`
	// LowBalanceOff stops the low-balance mail for this account. The operator
	// still hears about a short runway; webhook, Bark and Gotify notices are
	// separate and keep their own setting.
	LowBalanceOff bool `json:"low_balance_off,omitempty"`
}

var (
	NotifyTypeEmail   = "email"   // Email 邮件
	NotifyTypeWebhook = "webhook" // Webhook
	NotifyTypeBark    = "bark"    // Bark 推送
	NotifyTypeGotify  = "gotify"  // Gotify 推送
	// NotifyTypeTelegram sends to the Telegram account linked to the user.
	NotifyTypeTelegram = "telegram"
)
