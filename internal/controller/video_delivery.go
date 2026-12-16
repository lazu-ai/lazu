package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
	"gorm.io/gorm"
)

// videoWaitMax caps ?wait on GET /v1/videos/{id}. It stays well under the
// edge proxy's 100-second read timeout.
const videoWaitMax = 60

// videoWaitInterval is how often a waiting read looks at the job again. The
// worker polls the provider every 10 seconds, so a finished job is seen within
// a couple of seconds of the worker recording it.
var videoWaitInterval = 2 * time.Second

// videoJobViews renders video jobs for the API. A stored artifact carries a
// fresh signed link, its type, size and the time the file is deleted, so a
// finished job can be played or downloaded without another call.
func videoJobViews(ctx context.Context, jobs []model.MediaJob, includeRequest bool, now time.Time) []dto.MediaJobObject {
	views, _ := mediaJobViews(ctx, jobs, includeRequest, now)
	for i := range views {
		views[i].Object = "video"
	}
	return views
}

// mediaJobViews renders media jobs with their stored files described and
// signed. stored[i] says whether job i's file still exists; a finished job
// whose file is gone has passed its storage period.
func mediaJobViews(ctx context.Context, jobs []model.MediaJob, includeRequest bool, now time.Time) (views []dto.MediaJobObject, stored []bool) {
	views = make([]dto.MediaJobObject, len(jobs))
	stored = make([]bool, len(jobs))
	fileIDs := make([]string, 0, len(jobs))
	for i, job := range jobs {
		views[i] = job.ToDTO(includeRequest)
		if progress, eta, ok := model.MediaJobProgress(job, now); ok {
			views[i].Progress, views[i].EtaSeconds = &progress, &eta
		} else if job.Status == model.MediaJobStatusSucceeded {
			done := 100
			views[i].Progress = &done
		}
		for _, a := range views[i].Artifacts {
			fileIDs = append(fileIDs, a.FileID)
		}
		if len(views[i].Artifacts) == 0 && views[i].Artifact != nil && views[i].Artifact.FileID != "" {
			fileIDs = append(fileIDs, views[i].Artifact.FileID)
		}
	}
	if len(fileIDs) == 0 {
		return views, stored
	}
	files, err := model.GetFilesByIDs(fileIDs)
	if err != nil {
		return views, stored
	}
	for i := range views {
		job := jobs[i]
		attach := func(a *dto.MediaJobArtifact) bool {
			file, ok := files[a.FileID]
			if !ok || !jobOwnsFile(job, file) || file.ExpiresAt != nil && *file.ExpiresAt > 0 && *file.ExpiresAt <= now.Unix() {
				return false
			}
			a.MimeType, a.Bytes = file.MimeType, file.Bytes
			if file.ExpiresAt != nil {
				a.ExpiresAt = *file.ExpiresAt
			}
			file.Filename = videoDownloadFilename(job, file)
			if link, ok := service.SignFileLink(ctx, &file, service.FileLinkTTL, now); ok {
				a.URL, a.URLExpiresAt = link.URL, link.ExpiresAt
			}
			return true
		}
		for j := range views[i].Artifacts {
			if attach(&views[i].Artifacts[j]) {
				stored[i] = true
				if j == 0 {
					views[i].Artifact = &views[i].Artifacts[j]
				}
			}
		}
		if len(views[i].Artifacts) == 0 && views[i].Artifact != nil && views[i].Artifact.FileID != "" {
			stored[i] = attach(views[i].Artifact)
		}
	}
	return views, stored
}

func jobOwnsFile(job model.MediaJob, f model.File) bool {
	if f.UserID != job.UserID || f.ProjectID != job.ProjectID || f.Status != model.FileStatusProcessed {
		return false
	}
	if job.ProjectID == 0 && len(job.Operation) == 0 {
		return true
	}
	if job.ActorID() != f.ActorUserID && job.ProjectID > 0 {
		return false
	}
	return job.TokenID == nil && f.TokenID == nil || job.TokenID != nil && f.TokenID != nil && *job.TokenID == *f.TokenID
}

// videoDownloadFilename names a downloaded video after its job. The stored
// file keeps the provider's own name, which means nothing to the customer.
func videoDownloadFilename(job model.MediaJob, file model.File) string {
	ext := path.Ext(file.Filename)
	if ext == "" {
		if exts, _ := mime.ExtensionsByType(file.MimeType); len(exts) > 0 {
			ext = exts[0]
		} else {
			ext = ".mp4"
		}
	}
	return job.PublicID + ext
}

func videoJobView(ctx context.Context, job model.MediaJob, includeRequest bool, now time.Time) dto.MediaJobObject {
	return videoJobViews(ctx, []model.MediaJob{job}, includeRequest, now)[0]
}

func videoJobFinished(job *model.MediaJob) bool {
	return job.Status == model.MediaJobStatusSucceeded || job.Status == model.MediaJobStatusFailed
}

// parseVideoWait reads ?wait, the seconds a read may hold the connection open
// for an unfinished job. Absent means 0: answer at once.
func parseVideoWait(c *gin.Context) (int, bool) {
	raw := strings.TrimSpace(c.Query("wait"))
	if raw == "" {
		return 0, true
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 0 || seconds > videoWaitMax {
		writeControlPlaneReadError(c, types.ErrorCodeInvalidWait, types.D{"field": "wait", "max": strconv.Itoa(videoWaitMax)})
		return 0, false
	}
	return seconds, true
}

// waitForVideoJob re-reads an unfinished job until its status changes (queued
// to generating, or finished), the wait runs out or the client goes away, and
// returns the latest copy.
func waitForVideoJob(ctx context.Context, job *model.MediaJob, wait time.Duration, reload func() (*model.MediaJob, error)) *model.MediaJob {
	if wait <= 0 || videoJobFinished(job) {
		return job
	}
	initial := job.Status
	timer := time.NewTimer(wait)
	defer timer.Stop()
	ticker := time.NewTicker(videoWaitInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return job
		case <-timer.C:
			return job
		case <-ticker.C:
			latest, err := reload()
			if mediaReadRevoked(err) {
				return nil
			}
			if err != nil || latest == nil {
				continue
			}
			job = latest
			if videoJobFinished(job) || job.Status != initial {
				return job
			}
		}
	}
}

// GetVideoContent streams a finished video's file: GET /v1/videos/{id}/content.
func GetVideoContent(c *gin.Context) {
	job, ok := loadVideoJob(c)
	if !ok {
		return
	}
	writeMediaContent(c, job)
}

func writeMediaContent(c *gin.Context, job *model.MediaJob) {
	if job.Status != model.MediaJobStatusSucceeded || job.ArtifactFileID == "" {
		writeControlPlaneReadError(c, types.ErrorCodeVideoNotReady, types.D{"field": "id", "job_id": job.PublicID, "status": job.Status})
		return
	}
	file, err := model.GetFileByIDAndOwner(job.ArtifactFileID, job.UserID, job.ResourcePrincipal())
	if err != nil {
		writeMediaJobArtifactLookupError(c, err, job.ArtifactFileID)
		return
	}
	if !jobOwnsFile(*job, *file) {
		writeMediaJobArtifactLookupError(c, gorm.ErrRecordNotFound, file.ID)
		return
	}
	if file.ExpiresAt != nil && *file.ExpiresAt > 0 && *file.ExpiresAt <= time.Now().Unix() {
		writeControlPlaneCatalogError(c, types.ErrorCodeFileExpired, types.D{"field": "id", "file_id": file.ID})
		return
	}
	storageClient, err := service.EnsureUserFileStorageClient()
	if err != nil {
		writeControlPlaneCatalogError(c, types.ErrorCodeStorageNotConfigured, nil)
		return
	}
	if op := job.OperationInfo(); op != nil && len(op.Files) > 0 {
		for _, item := range op.Files {
			if item.FileID != file.ID {
				continue
			}
			data, ok := readManagedFile(c, *file, item)
			if !ok {
				return
			}
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": videoDownloadFilename(*job, *file)}))
			c.DataFromReader(http.StatusOK, file.Bytes, file.MimeType, bytes.NewReader(data), nil)
			return
		}
		writeMediaJobArtifactLookupError(c, gorm.ErrRecordNotFound, file.ID)
		return
	}
	body, err := storageClient.Get(c.Request.Context(), file.StorageKey)
	if err != nil {
		writeControlPlaneCatalogError(c, types.ErrorCodeFileStorageFailed, types.D{"operation": "download"})
		return
	}
	defer body.Close()
	headers := map[string]string{
		"Content-Disposition":    mime.FormatMediaType("attachment", map[string]string{"filename": videoDownloadFilename(*job, *file)}),
		"X-Content-Type-Options": "nosniff",
	}
	c.DataFromReader(http.StatusOK, file.Bytes, file.MimeType, body, headers)
}

// loadVideoJob finds the caller's video job named in the path, writing the
// error itself when there is none.
func loadVideoJob(c *gin.Context) (*model.MediaJob, bool) {
	job, err := model.GetMediaJobByPublicIDAndUser(c.Param("id"), c.GetInt("id"), model.RequestResourcePrincipal(c))
	if err != nil {
		writeMediaJobLookupError(c, err, c.Param("id"))
		return nil, false
	}
	if job.Kind != model.MediaJobKindVideo {
		writeControlPlaneCatalogError(c, types.ErrorCodeVideoNotFound, types.D{"field": "id", "job_id": c.Param("id")})
		return nil, false
	}
	if !authorizeMediaJobTokenAccess(c, job.ModelName) || !authorizeEphemeralVideoJobRead(c, job) {
		return nil, false
	}
	return job, true
}

// videoEventsEvery is how often the event stream reports an unfinished job;
// well inside the edge proxy's idle timeout.
var videoEventsEvery = 5 * time.Second

// videoEventsMax ends a stream that has been open this long; the client opens
// a new one if the job is still running.
var videoEventsMax = 15 * time.Minute

// StreamVideoJobEvents answers GET /v1/videos/{id}/events with Server-Sent
// Events: the job at once, then every few seconds while it runs ("progress",
// or "status" when its status changes), and "done" with the finished job,
// its download link included, before the stream closes.
func StreamVideoJobEvents(c *gin.Context) {
	job, ok := loadVideoJob(c)
	if !ok {
		return
	}
	streamMediaJobEvents(c, job)
}
func StreamMediaJobEvents(c *gin.Context) {
	job, ok := loadAuthorizedMedia(c)
	if ok {
		streamMediaJobEvents(c, job)
	}
}
func streamMediaJobEvents(c *gin.Context, job *model.MediaJob) {
	ctx := c.Request.Context()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	send := func(event string, job *model.MediaJob) bool {
		var body bytes.Buffer
		encoder := json.NewEncoder(&body)
		// Keep a signed link's "&"s readable to anyone reading the stream.
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(mediaView(c, job, false)); err != nil {
			return false
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, bytes.TrimSpace(body.Bytes())); err != nil {
			return false
		}
		c.Writer.Flush()
		return ctx.Err() == nil
	}

	if videoJobFinished(job) {
		send("done", job)
		return
	}
	if !send("status", job) {
		return
	}
	deadline := time.NewTimer(videoEventsMax)
	defer deadline.Stop()
	ticker := time.NewTicker(videoEventsEvery)
	defer ticker.Stop()
	status := job.Status
	for {
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-ticker.C:
			latest, err := reloadMediaJob(c, job)
			if mediaReadRevoked(err) {
				return
			}
			if err != nil || latest == nil {
				continue
			}
			job = latest
			if videoJobFinished(job) {
				send("done", job)
				return
			}
			event := "progress"
			if job.Status != status {
				event, status = "status", job.Status
			}
			if !send(event, job) {
				return
			}
		}
	}
}
