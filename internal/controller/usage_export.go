package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
	"gorm.io/gorm"
)

func validExport(c *gin.Context, content, format string) bool {
	if format != "csv" && format != "xlsx" {
		httperr.Code(c, types.ErrorCodeUsageExportFormatInvalid, types.D{"format": format})
		return false
	}
	if content != "rows" && content != "day" && content != "day_model" {
		httperr.Invalid(c, "content")
		return false
	}
	return true
}

func exportRequest(c *gin.Context, estimate bool) {
	var p model.ExportParams
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 65536)
	if err := c.ShouldBindJSON(&p); err != nil {
		httperr.Invalid(c, "body")
		return
	}
	if !validExport(c, p.Content, p.Format) {
		return
	}
	if !service.ValidTimezone(p.Timezone) {
		httperr.Invalid(c, "timezone")
		return
	}
	if p.StartAt <= 0 || p.StartAt >= p.EndAt || p.EndAt > time.Now().Unix() {
		httperr.Code(c, types.ErrorCodeUsageExportRange)
		return
	}
	if p.Scope != "self" && p.Scope != "global" {
		httperr.Invalid(c, "scope")
		return
	}
	if p.Scope == "global" && resolveDashboardScopeRole(c.GetInt("role"), p.Scope) < common.RoleRootUser {
		projectFailure(c, model.ErrProjectForbidden)
		return
	}
	f := &p.Filters
	if f.Status != "" && f.Status != "success" && f.Status != "failed" || f.Type != 0 && f.Type != model.LogTypeConsume && f.Type != model.LogTypeError && f.Type != model.LogTypeRefund {
		httperr.Invalid(c, "filters")
		return
	}
	f.Team = false
	if p.Scope == "self" {
		if f.Result != "" && f.Result != "rejected" {
			httperr.Invalid(c, "filters")
			return
		}
		f.Channel = ""
		f.ChannelMatch = ""
		f.UserMatch = ""
		f.Username = ""
	} else {
		f.TokenID, f.Result, f.Reason, f.EffortClamped = "", "", "", false
	}
	if !service.NormalizeExportColumns(&p) {
		httperr.Invalid(c, "columns")
		return
	}
	j := model.UsageExport{UserID: c.GetInt("id"), Source: "manual", Language: common.MailLang(c.GetHeader("Accept-Language")), ExportParams: p}
	if p.Scope == "self" || f.Project != "" {
		pc, ok := legacyProjectContext(c, f.Project)
		if !ok {
			return
		}
		access, err := model.NewProjectLogAccess(pc.Project, pc.Member)
		if err == nil && p.Scope == "self" {
			err = access.Narrow(c.Request.Context(), string(f.UserID), f.TokenID)
			j.Filters.Team = pc.Member.IsManager()
		}
		if err != nil {
			projectFailure(c, err)
			return
		}
		j.ProjectID = pc.Project.ID
	}
	if estimate {
		reader, err := j.Reader(c.Request.Context())
		if err != nil {
			httperr.Write(c, err)
			return
		}
		stats, err := reader.Estimate()
		if err != nil {
			httperr.Write(c, err)
			return
		}
		common.ApiSuccess(c, stats)
		return
	}
	stats, err := model.ExportHistory(c.Request.Context())
	if err != nil {
		httperr.Write(c, err)
		return
	}
	earliest := stats.EarliestRowsAt
	if !j.NeedsDetails() {
		earliest = stats.EarliestSummaryAt
	}
	if p.StartAt < earliest {
		httperr.Code(c, types.ErrorCodeUsageExportRange)
		return
	}
	enqueueExport(c, &j)
}

func EstimateUsageExport(c *gin.Context) { exportRequest(c, true) }
func CreateUsageExport(c *gin.Context)   { exportRequest(c, false) }
func enqueueExport(c *gin.Context, j *model.UsageExport) {
	if err := model.EnqueueUsageExport(model.CoreDB().WithContext(c.Request.Context()), j); err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, j)
}

func ownedExports(c *gin.Context) *gorm.DB {
	return model.CoreDB().WithContext(c.Request.Context()).Where("user_id = ?", c.GetInt("id"))
}

func ListUsageExports(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit < 1 {
		limit = 20
	}
	jobs := []model.UsageExport{}
	if err := ownedExports(c).Order("created_at DESC, id DESC").Limit(min(limit, 100)).Find(&jobs).Error; err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"items": jobs})
}

func ownedExport(c *gin.Context) (model.UsageExport, bool) {
	var j model.UsageExport
	err := ownedExports(c).Where("public_id = ?", c.Param("id")).Take(&j).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || j.Scope == "global" && c.GetInt("role") < common.RoleRootUser {
		httperr.Code(c, types.ErrorCodeUsageExportNotFound)
		return j, false
	}
	if err != nil {
		httperr.Write(c, err)
		return j, false
	}
	return j, true
}

func CancelUsageExport(c *gin.Context) { changeExport(c, false) }
func RetryUsageExport(c *gin.Context)  { changeExport(c, true) }
func changeExport(c *gin.Context, retry bool) {
	j, ok := ownedExport(c)
	if !ok {
		return
	}
	if err := j.ChangeState(model.CoreDB().WithContext(c.Request.Context()), retry); err != nil {
		if errors.Is(err, model.ErrExportState) || errors.Is(err, gorm.ErrDuplicatedKey) {
			httperr.Code(c, types.ErrorCodeUsageExportState)
		} else {
			httperr.Write(c, err)
		}
		return
	}
	if current, ok := ownedExport(c); ok {
		common.ApiSuccess(c, current)
	}
}

func RerunUsageExport(c *gin.Context) {
	j, ok := ownedExport(c)
	if !ok {
		return
	}
	if j.Status != "expired" && j.Status != "ready" && j.Status != "cancelled" {
		httperr.Code(c, types.ErrorCodeUsageExportState)
		return
	}
	enqueueExport(c, &model.UsageExport{UserID: j.UserID, ProjectID: j.ProjectID, Source: "manual", Language: j.Language, ExportParams: j.ExportParams})
}

func DeleteUsageExport(c *gin.Context) {
	j, ok := ownedExport(c)
	if !ok {
		return
	}
	// Invalidate the claim before touching storage. A concurrent PUT that
	// loses its ready transition also removes its own attempt's object.
	q := ownedExports(c).Model(&model.UsageExport{}).Where("id = ?", j.ID)
	if err := q.Select("status", "active_key").Updates(model.UsageExport{Status: "cancelled"}).Error; err != nil {
		httperr.Write(c, err)
		return
	}
	j, ok = ownedExport(c)
	if !ok {
		return
	}
	if err := service.DeleteUsageObject(c.Request.Context(), j.StorageKey); err != nil {
		httperr.Write(c, err)
		return
	}
	if err := ownedExports(c).Where("id = ?", j.ID).Delete(&model.UsageExport{}).Error; err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, true)
}

func DownloadUsageExport(c *gin.Context) {
	j, ok := ownedExport(c)
	if !ok {
		return
	}
	if j.Status == "expired" {
		httperr.Code(c, types.ErrorCodeUsageExportExpired)
		return
	}
	if j.Status != "ready" {
		httperr.Code(c, types.ErrorCodeUsageExportState)
		return
	}
	if j.ProjectID != 0 {
		pc, ok := legacyProjectContext(c, j.Filters.Project)
		if !ok {
			return
		}
		if pc.Project.ID != j.ProjectID || j.Filters.Team && !pc.Member.IsManager() {
			projectFailure(c, model.ErrProjectForbidden)
			return
		}
	}
	body, err := service.OpenUsageExport(c.Request.Context(), j.StorageKey)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	defer body.Close()
	loc, err := time.LoadLocation(j.Timezone)
	if err != nil {
		httperr.Write(c, err)
		return
	}
	date := func(ts int64) string { return time.Unix(ts, 0).In(loc).Format("20060102") }
	name := fmt.Sprintf("usage-%s-%s-%s.%s", j.Content, date(j.StartAt), date(j.EndAt-1), j.Format)
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Type", service.ExportMIME(j.Format))
	c.Header("Content-Length", strconv.FormatInt(j.Bytes, 10))
	if n, err := io.Copy(c.Writer, body); err == nil && n == j.Bytes && j.DownloadedAt == 0 {
		if err := ownedExports(c).Model(&model.UsageExport{}).Where("id = ? AND downloaded_at = 0", j.ID).Update("downloaded_at", time.Now().Unix()).Error; err != nil {
			common.SysError(err.Error())
		}
	}
}

func GetUsageExportSchedule(c *gin.Context) {
	s := model.UsageExportSchedule{Content: "rows", Format: "csv"}
	if err := ownedExports(c).Limit(1).Find(&s).Error; err != nil {
		httperr.Write(c, err)
		return
	}
	common.ApiSuccess(c, struct {
		model.UsageExportSchedule
		Timezone string `json:"timezone"`
	}{UsageExportSchedule: s, Timezone: model.ExportZone().String()})
}

func PutUsageExportSchedule(c *gin.Context) {
	var input struct {
		Enabled *bool  `json:"enabled"`
		Content string `json:"content"`
		Format  string `json:"format"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.Enabled == nil {
		httperr.Invalid(c, "body")
		return
	}
	if !validExport(c, input.Content, input.Format) {
		return
	}
	s := model.UsageExportSchedule{UserID: c.GetInt("id"), Enabled: *input.Enabled, Content: input.Content, Format: input.Format}
	if err := model.SaveExportSchedule(model.CoreDB().WithContext(c.Request.Context()), s, time.Now()); err != nil {
		httperr.Write(c, err)
		return
	}
	GetUsageExportSchedule(c)
}
