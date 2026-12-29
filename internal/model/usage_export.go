package model

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxUsageExportRows = 2000000

// The console's log filters originate as query strings. Accept numeric IDs
// and log types from JSON callers as well, and persist one canonical form.
type ExportSelector string

func (v *ExportSelector) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*v = ExportSelector(strings.TrimSpace(s))
		return nil
	}
	if string(b) == "null" {
		*v = ""
		return nil
	}
	n, err := strconv.Atoi(string(b))
	if err == nil {
		*v = ExportSelector(strconv.Itoa(n))
	}
	return err
}

type ExportLogType int

func (v *ExportLogType) UnmarshalJSON(b []byte) error {
	var raw ExportSelector
	if err := raw.UnmarshalJSON(b); err != nil {
		return err
	}
	if raw == "" {
		*v = 0
		return nil
	}
	n, err := strconv.Atoi(string(raw))
	*v = ExportLogType(n)
	return err
}

type ExportFilters struct {
	Model        string         `json:"model_name,omitempty"`
	Username     string         `json:"username,omitempty"`
	Token        string         `json:"token_name,omitempty"`
	Channel      ExportSelector `json:"channel,omitempty"`
	Group        string         `json:"group,omitempty"`
	Client       string         `json:"client,omitempty"`
	UserID       ExportSelector `json:"user_id,omitempty"`
	Type         ExportLogType  `json:"type,omitempty"`
	Status       string         `json:"status,omitempty"`
	Project      string         `json:"project_id,omitempty"`
	Query        string         `json:"q,omitempty"`
	UserMatch    string         `json:"user_match,omitempty"`
	ModelMatch   string         `json:"model_match,omitempty"`
	TokenMatch   string         `json:"token_match,omitempty"`
	ChannelMatch string         `json:"channel_match,omitempty"`
	// A project log opened from a Key, a rejection count or an effort notice
	// is narrowed by these. They apply to scope "self" only.
	TokenID       string `json:"token_id,omitempty"`
	Result        string `json:"result,omitempty"`
	Reason        string `json:"reason,omitempty"`
	EffortClamped bool   `json:"effort_clamped,omitempty"`
	// Team is set by the server when a project manager starts the export: it
	// then covers every member, as the manager's log does. Without it the
	// export holds only its owner's requests.
	Team bool `json:"team,omitempty"`
}

type ExportParams struct {
	StartAt  int64         `json:"start_at"`
	EndAt    int64         `json:"end_at"`
	Timezone string        `json:"timezone"`
	Scope    string        `json:"scope"`
	Content  string        `json:"content"`
	Format   string        `json:"format"`
	Columns  []string      `json:"columns" gorm:"serializer:json;type:text"`
	Filters  ExportFilters `json:"filters" gorm:"serializer:json;type:text"`
}

type UsageExport struct {
	ID           int64  `json:"-" gorm:"primaryKey;index:idx_export_fifo,priority:3;index:idx_export_owner,priority:3"`
	PublicID     string `json:"id" gorm:"uniqueIndex"`
	UserID       int    `json:"-" gorm:"index:idx_export_owner,priority:1"`
	ProjectID    int    `json:"-"`
	Language     string `json:"-"`
	Source       string `json:"source"`
	ExportParams `gorm:"embedded"`
	Status       string  `json:"status" gorm:"index:idx_export_fifo,priority:1;index:idx_export_stale,priority:1;index:idx_export_expiry,priority:1"`
	ActiveKey    *string `json:"-" gorm:"uniqueIndex"`
	Attempt      string  `json:"-"`
	Heartbeat    int64   `json:"-" gorm:"index:idx_export_stale,priority:2"`
	Progress     int     `json:"progress"`
	RowCount     int64   `json:"row_count"`
	Bytes        int64   `json:"bytes"`
	ErrorCode    string  `json:"error_code"`
	StorageKey   string  `json:"-" gorm:"index:idx_export_orphans,where:storage_key <> '' AND (status = 'failed' OR status = 'cancelled')"`
	CreatedAt    int64   `json:"created_at" gorm:"index:idx_export_fifo,priority:2;index:idx_export_owner,priority:2"`
	StartedAt    int64   `json:"-"`
	FinishedAt   int64   `json:"finished_at"`
	ExpiresAt    int64   `json:"expires_at" gorm:"index:idx_export_expiry,priority:2"`
	DownloadedAt int64   `json:"downloaded_at"`
	Deduplicated bool    `json:"deduplicated,omitempty" gorm:"-"`
}

func (j UsageExport) key() string {
	data, _ := json.Marshal(j.ExportParams)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%s/%s/%s", j.UserID, j.ProjectID, j.Source, j.Language, data))))
}

func (j *UsageExport) AfterFind(*gorm.DB) error {
	if j.Status == "ready" && j.ExpiresAt <= time.Now().Unix() {
		j.Status = "expired"
	}
	return nil
}

func EnqueueUsageExport(db *gorm.DB, j *UsageExport) error {
	key := j.key()
	j.ActiveKey = &key
	j.PublicID = common.GeneratePublicID("exp")
	j.Status = "queued"
	for {
		result := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "active_key"}}, DoNothing: true}).Create(j)
		if result.Error != nil || result.RowsAffected == 1 {
			return result.Error
		}
		var existing UsageExport
		err := db.Where("active_key = ?", key).Take(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err == nil {
			*j = existing
			j.Deduplicated = true
		}
		return err
	}
}

func ClaimUsageExport(db *gorm.DB, now int64) (UsageExport, error) {
	var j UsageExport
	err := db.Transaction(func(tx *gorm.DB) error {
		q := tx.Where("status = ?", "queued").Order("created_at, id")
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		r := q.Limit(1).Find(&j)
		if r.Error != nil || j.ID == 0 {
			return r.Error
		}
		j.Status = "running"
		j.Attempt = common.GeneratePublicID("run")
		j.StartedAt = now
		j.Heartbeat = now
		r = tx.Model(&j).Where("status = ?", "queued").Select("status", "attempt", "started_at", "heartbeat").Updates(&j)
		if r.RowsAffected == 0 {
			j = UsageExport{}
		}
		return r.Error
	})
	return j, err
}

var ErrExportState = errors.New("export state changed")

func (j *UsageExport) Running(db *gorm.DB) *gorm.DB {
	return db.Model(&UsageExport{}).Where("id = ? AND status = ? AND attempt = ?", j.ID, "running", j.Attempt)
}

func ExportChanged(r *gorm.DB) error {
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrExportState
	}
	return nil
}

func (j *UsageExport) ChangeState(db *gorm.DB, retry bool) error {
	q := db.Model(&UsageExport{}).Where("id = ? AND user_id = ?", j.ID, j.UserID)
	if retry {
		key := j.key()
		return ExportChanged(q.Where("status = ?", "failed").Select("status", "active_key", "progress", "started_at", "finished_at", "error_code", "row_count", "bytes").Updates(UsageExport{Status: "queued", ActiveKey: &key}))
	}
	return ExportChanged(q.Where("status IN ?", []string{"running", "queued"}).Select("status", "active_key", "finished_at").Updates(UsageExport{Status: "cancelled", FinishedAt: time.Now().Unix()}))
}

type UsageExportSchedule struct {
	UserID    int    `json:"-" gorm:"primaryKey;autoIncrement:false"`
	Enabled   bool   `json:"enabled" gorm:"index:idx_export_due,priority:1"`
	Content   string `json:"content"`
	Format    string `json:"format"`
	LastRunAt int64  `json:"last_run_at"`
	NextRunAt int64  `json:"next_run_at" gorm:"index:idx_export_due,priority:2"`
	CreatedAt int64  `json:"-"`
	UpdatedAt int64  `json:"-"`
}

func ExportZone() *time.Location {
	loc, err := time.LoadLocation(common.AppConfig.Upload.Timezone)
	if err != nil || loc == nil {
		loc, _ = time.LoadLocation("Asia/Shanghai")
		if loc == nil {
			loc = time.FixedZone("Asia/Shanghai", 8*3600)
		}
	}
	return loc
}

func SaveExportSchedule(db *gorm.DB, s UsageExportSchedule, now time.Time) error {
	now = now.In(ExportZone())
	if s.Enabled {
		due := time.Date(now.Year(), now.Month(), 1, 9, 0, 0, 0, now.Location())
		if due.Before(now) {
			due = due.AddDate(0, 1, 0)
		}
		s.NextRunAt = due.Unix()
	} else {
		s.NextRunAt = 0
	}
	s.LastRunAt = 0
	return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}}, DoUpdates: clause.Assignments(map[string]interface{}{
		"enabled": s.Enabled, "content": s.Content, "format": s.Format, "updated_at": now.Unix(),
		"next_run_at": gorm.Expr("CASE WHEN usage_export_schedules.enabled AND ? THEN usage_export_schedules.next_run_at ELSE ? END", s.Enabled, s.NextRunAt),
	})}).Create(&s).Error
}
