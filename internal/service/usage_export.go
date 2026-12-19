package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/model"
	"gorm.io/gorm"
)

func ExportMIME(format string) string {
	if format == "xlsx" {
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "text/csv; charset=utf-8"
}

// Local keys are resolved only by the authenticated export handlers.
// They never enter the public file namespace or customer quota accounting.
const localExportPrefix = "local-export:"

func localExportStorage() bool {
	cfg := common.AppConfig.ArtifactStorage
	return !cfg.Enable || !cfg.S3.IsConfigured()
}

func LogUsageExportStorage() {
	if localExportStorage() {
		common.SysLog("usage exports use private local storage at " + filepath.Join(common.GetDataDir(), "usage-exports") + "; API and jobs must share this directory")
	}
}

func localExportPath(key string) string {
	return filepath.Join(common.GetDataDir(), "usage-exports", filepath.Base(strings.TrimPrefix(key, localExportPrefix)))
}

func OpenUsageExport(ctx context.Context, key string) (io.ReadCloser, error) {
	if strings.HasPrefix(key, localExportPrefix) {
		return os.Open(localExportPath(key))
	}
	client, err := EnsureUserFileStorageClient()
	if err != nil {
		return nil, err
	}
	return client.Get(ctx, key)
}
func DeleteUsageObject(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	if strings.HasPrefix(key, localExportPrefix) {
		err := os.Remove(localExportPath(key))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	client, err := EnsureUserFileStorageClient()
	if err != nil {
		return err
	}
	return client.Delete(ctx, key)
}
func putExport(ctx context.Context, key string, file *os.File, format string) error {
	if strings.HasPrefix(key, localExportPrefix) {
		path := localExportPath(key)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, file)
		return errors.Join(err, dst.Close())
	}
	client, err := EnsureUserFileStorageClient()
	if err != nil {
		return err
	}
	return client.Put(ctx, key, file, ExportMIME(format))
}

func RunUsageExport(ctx context.Context) error {
	db := model.CoreDB().WithContext(ctx)
	j, err := model.ClaimUsageExport(db, time.Now().Unix())
	if err != nil || j.ID == 0 {
		return err
	}
	user, err := model.GetUserById(j.UserID, false)
	if err == nil && (user.Status != common.UserStatusEnabled || j.Scope == "global" && user.Role < common.RoleRootUser) {
		err = model.ErrProjectForbidden
	}
	if err == nil && j.ProjectID > 0 {
		var m model.ProjectMember
		err = db.Where("project_id = ? AND user_id = ? AND status IN ?", j.ProjectID, j.UserID, []string{model.ProjectMemberActive, model.ProjectMemberSuspended}).Take(&m).Error
	}
	if err == nil {
		err = generateExport(ctx, db, &j, user.PublicID)
	}
	if err != nil {
		code := "export_failed"
		switch {
		case errors.Is(err, model.ErrExportHistory):
			code = "history_unavailable"
		case errors.Is(err, errExportLimit):
			code = "too_many_rows"
		case errors.Is(err, context.DeadlineExceeded):
			code = "timeout"
		}
		result := j.Running(model.CoreDB()).Select("status", "active_key", "finished_at", "error_code").Updates(model.UsageExport{Status: "failed", FinishedAt: time.Now().Unix(), ErrorCode: code})
		if errors.Is(err, model.ErrExportState) {
			return result.Error
		}
		return errors.Join(err, result.Error)
	}
	if j.Source == "monthly" {
		return notifyExport(user, j)
	}
	return nil
}

func generateExport(ctx context.Context, db *gorm.DB, j *model.UsageExport, owner string) error {
	r, err := j.Reader(ctx)
	if err != nil {
		return err
	}
	estimate, err := r.Estimate()
	if err != nil {
		return err
	}
	if j.Content == "rows" {
		if err = r.CheckDetails(j.StartAt, j.EndAt, estimate.EarliestRowsAt); err != nil {
			return err
		}
	} else if estimate.EarliestRowsAt == 0 || j.StartAt < estimate.EarliestRowsAt {
		// A UTC-hour slice cannot be divided across a fractional-offset
		// midnight after retention has removed the underlying requests.
		if err = j.Days(func(_ string, from, to int64) error {
			if from%3600 != 0 {
				if err := r.CheckDetails(from, min(to, from+3600-from%3600), estimate.EarliestRowsAt); err != nil {
					return err
				}
			}
			if to%3600 != 0 {
				return r.CheckDetails(max(from, to-to%3600), to, estimate.EarliestRowsAt)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	last := time.Now()
	check := func(count int64) error {
		if time.Since(last) < 2*time.Second {
			var active int64
			if err := j.Running(db).Count(&active).Error; err != nil {
				return err
			}
			if active == 0 {
				return model.ErrExportState
			}
			return nil
		}
		last = time.Now()
		// Reserve progress for the remaining windows even if a sampled
		// estimate is exhausted early. Keep single-day progress row-based.
		duration := j.EndAt - j.StartAt
		progress := min(int64(100), count*100/max(estimate.Rows, 1))
		if duration > 24*60*60 && j.Content == "rows" {
			byTime := r.ScannedSeconds * 100 / duration
			if estimate.Rows == 0 {
				progress = byTime
			} else {
				progress = (progress + byTime) / 2
			}
		}
		return model.ExportChanged(j.Running(db).Select("heartbeat", "progress").Updates(model.UsageExport{Heartbeat: last.Unix(), Progress: int(min(99, progress))}))
	}
	file, err := os.CreateTemp("", "usage-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	var output exportFile
	if err = output.render(file, *j, r, check); err != nil {
		return err
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	key := BuildUserFileStorageKey(owner, "usage-export", time.Now())
	if localExportStorage() {
		key = localExportPrefix + j.Attempt
	}
	// Persist the object reference before PUT so crash recovery can reap it.
	if err = model.ExportChanged(j.Running(db).Update("storage_key", key)); err != nil {
		return err
	}
	if err = putExport(ctx, key, file, j.Format); err == nil {
		ttl := 24 * time.Hour
		if j.Source == "monthly" {
			ttl *= 30
		}
		now := time.Now()
		err = model.ExportChanged(j.Running(db).Select("status", "progress", "active_key", "row_count", "bytes", "finished_at", "expires_at").Updates(model.UsageExport{
			Status: "ready", Progress: 100, RowCount: output.count, Bytes: size, FinishedAt: now.Unix(), ExpiresAt: now.Add(ttl).Unix(),
		}))
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return errors.Join(err, DeleteUsageObject(cleanup, key))
	}
	return nil
}

func notifyExport(user *model.User, j model.UsageExport) error {
	if !common.EmailTransportConfigured() || user.Email == "" {
		common.SysLog("monthly usage export ready, skipping mail without transport or recipient")
		return nil
	}
	lang := common.MailLang(user.GetSetting().Language)
	title := common.MailText(lang, "月度用量导出已完成", "Your monthly usage export is ready")
	body, err := common.RenderMail(common.Mail{Lang: lang, Title: title, Lead: common.MailText(lang, "请登录控制台，在 30 天内下载文件。", "Sign in to the console to download your file within 30 days."), Blocks: []common.MailBlock{{
		LinkLabel: common.MailText(lang, "查看导出记录", "View exports"), LinkURL: common.MailSiteURL("/console/usage?export=" + j.PublicID),
	}}})
	if err != nil {
		return err
	}
	return common.SendMail(common.MailMeta{Kind: common.MailKindNotice, Template: "usage_export", Lang: lang, UserID: j.UserID}, title, user.Email, body)
}

func ScheduleUsageExports(db *gorm.DB, now time.Time) error {
	var due []model.UsageExportSchedule
	if err := db.Where("enabled = ? AND next_run_at <= ?", true, now.Unix()).Order("next_run_at").Limit(100).Find(&due).Error; err != nil {
		return err
	}
	var failures []error
	for _, s := range due {
		err := db.Transaction(func(tx *gorm.DB) error {
			when := time.Unix(s.NextRunAt, 0).In(model.ExportZone())
			end := localMidnight(when)
			res := tx.Model(&s).Where("enabled = ? AND next_run_at = ? AND content = ? AND format = ?", true, s.NextRunAt, s.Content, s.Format).Updates(model.UsageExportSchedule{NextRunAt: when.AddDate(0, 1, 0).Unix(), LastRunAt: now.Unix()})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			var u model.User
			err := tx.First(&u, s.UserID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && u.Status != common.UserStatusEnabled {
				return tx.Model(&s).Update("enabled", false).Error
			}
			if err != nil {
				return err
			}
			j := model.UsageExport{UserID: s.UserID, Source: "monthly", Language: common.MailLang(u.GetSetting().Language), ExportParams: model.ExportParams{
				Scope: "self", Content: s.Content, Format: s.Format, Timezone: when.Location().String(), StartAt: end.AddDate(0, -1, 0).Unix(), EndAt: end.Unix(),
			}}
			if u.Role >= common.RoleRootUser {
				j.Scope = "global"
			} else {
				var p model.Project
				if err := tx.Select("id").Where("owner_user_id = ?", s.UserID).First(&p).Error; err != nil {
					return err
				}
				j.ProjectID = p.ID
			}
			NormalizeExportColumns(&j.ExportParams)
			return model.EnqueueUsageExport(tx, &j)
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func CleanupUsageExports(ctx context.Context, now int64) error {
	db := model.CoreDB().WithContext(ctx)
	stale := db.Model(&model.UsageExport{}).Where("status = ? AND heartbeat < ?", "running", now-1800).Select("status", "active_key", "finished_at", "error_code").Updates(model.UsageExport{Status: "failed", FinishedAt: now, ErrorCode: "timeout"})
	if stale.Error != nil {
		return stale.Error
	}
	var jobs []model.UsageExport
	if err := db.Where("(status = 'ready' AND expires_at <= ?) OR ((status = 'failed' OR status = 'cancelled') AND storage_key <> '')", now).Limit(100).Find(&jobs).Error; err != nil {
		return err
	}
	var failures []error
	for _, j := range jobs {
		if err := DeleteUsageObject(ctx, j.StorageKey); err != nil {
			failures = append(failures, fmt.Errorf("delete export %s: %w", j.PublicID, err))
			continue
		}
		q := db.Model(&model.UsageExport{}).Where("id = ? AND storage_key = ?", j.ID, j.StorageKey)
		var result *gorm.DB
		if j.Status == "expired" || j.Status == "ready" {
			result = q.Where("status = ?", "ready").Select("status", "storage_key").Updates(model.UsageExport{Status: "expired"})
		} else {
			result = q.Update("storage_key", "")
		}
		if err := result.Error; err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
