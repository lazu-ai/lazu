package controller

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/httperr"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/pkg/billing"
	"gorm.io/gorm"
)

type mediaPreference struct {
	async bool
	wait  time.Duration
}

// Read all field lines, including those separated by an intermediary. A
// quoted value may itself contain commas or a string like "wait=5".
func mediaDeliveryOptions(h http.Header) []string {
	var options []string
	for _, line := range h.Values("Prefer") {
		start := 0
		quoted, escaped := false, false
		for i := 0; i <= len(line); i++ {
			if i == len(line) || line[i] == ',' && !quoted {
				item, _, _ := strings.Cut(line[start:i], ";")
				name, value, hasValue := strings.Cut(item, "=")
				switch strings.ToLower(strings.TrimSpace(name)) {
				case "respond-async":
					if !hasValue {
						options = append(options, "respond-async")
					}
				case "wait":
					options = append(options, "wait="+strings.TrimSpace(value))
				}
				start = i + 1
			} else if escaped {
				escaped = false
			} else if quoted && line[i] == '\\' {
				escaped = true
			} else if line[i] == '"' {
				quoted = !quoted
			}
		}
	}
	return options
}

func validMediaOperationHeader(h http.Header) bool {
	keys := h.Values("Idempotency-Key")
	return len(keys) == 0 || len(keys) == 1 && strings.TrimSpace(keys[0]) != ""
}

func mediaDeliveryPreference(c *gin.Context, asyncDefault bool) (mediaPreference, bool) {
	p := mediaPreference{async: asyncDefault}
	options := mediaDeliveryOptions(c.Request.Header)
	if len(options) > 1 || !validMediaOperationHeader(c.Request.Header) {
		writeControlPlaneCatalogError(c, types.ErrorCodeInvalidRequest, types.D{"field": "headers", "reason": "use one delivery preference and one nonempty idempotency key"})
		return p, false
	}
	for _, option := range options {
		switch {
		case option == "respond-async":
			p.async = true
		case strings.HasPrefix(option, "wait="):
			raw := strings.TrimPrefix(option, "wait=")
			seconds, err := strconv.Atoi(raw)
			if err != nil || seconds < 1 || seconds > videoWaitMax || strings.HasPrefix(raw, "+") {
				writeControlPlaneReadError(c, types.ErrorCodeInvalidWait, types.D{"field": "Prefer", "max": strconv.Itoa(videoWaitMax)})
				return p, false
			}
			p.async = false
			p.wait = time.Duration(seconds) * time.Second
		}
	}
	if !p.async && p.wait == 0 {
		p.wait = time.Duration(common.NormalizeRelayTimeoutSeconds(common.RelayTimeout)) * time.Second
	}
	return p, true
}

// HTTP framing, multipart boundaries and JSON object key order may change
// when an SDK retries. File order within the same field remains significant.
func mediaFingerprint(contentType string, body []byte) (string, error) {
	h := sha256.New()
	mt, params, _ := mime.ParseMediaType(contentType)
	if mt == "multipart/form-data" {
		r := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		var fields []struct{ key, value string }
		for {
			part, err := r.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return "", err
			}
			if len(fields) >= 256 {
				return "", errors.New("too many multipart fields")
			}
			digest := sha256.New()
			if _, err = io.Copy(digest, part); err != nil {
				return "", err
			}
			fields = append(fields, struct{ key, value string }{part.FormName(), fmt.Sprintf("%q/%q/%x", part.FileName(), part.Header.Get("Content-Type"), digest.Sum(nil))})
		}
		sort.SliceStable(fields, func(i, j int) bool { return fields[i].key < fields[j].key })
		for _, item := range fields {
			fmt.Fprintf(h, "%q=%q\n", item.key, item.value)
		}
	} else {
		var input map[string]any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if !json.Valid(body) || decoder.Decode(&input) != nil || input == nil {
			return "", errors.New("invalid operation body")
		}
		if err := json.NewEncoder(h).Encode(input); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// A waiter never polls the provider. Cache one in-flight read per authorized
// resource and logical credential, briefly enough to absorb staggered ticks.
type mediaReadKey struct {
	id                          string
	user, project, actor, token int
	ephemeral                   uint
	all                         bool
}
type mediaRead struct {
	ready chan struct{}
	job   *model.MediaJob
	err   error
}

var mediaReads sync.Map

func reloadMediaJob(c *gin.Context, job *model.MediaJob) (*model.MediaJob, error) {
	principal := model.RequestResourcePrincipal(c)
	key := mediaReadKey{id: job.PublicID, user: c.GetInt("id"), project: principal.ProjectID, actor: principal.ActorUserID, token: principal.TokenID, all: principal.ConsoleReadAll}
	if credential, ok := common.GetContextKeyType[*model.EphemeralCredential](c, constant.ContextKeyEphemeralCredential); ok && credential != nil {
		key.ephemeral = credential.ID
	}
	entry := &mediaRead{ready: make(chan struct{})}
	v, loaded := mediaReads.LoadOrStore(key, entry)
	if loaded {
		entry = v.(*mediaRead)
		select {
		case <-entry.ready:
		case <-c.Request.Context().Done():
			return nil, c.Request.Context().Err()
		}
	} else {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
		defer cancel()
		if key.token > 0 && key.project > 0 {
			var actor model.ProjectPrincipal
			if model.IdentitySnapshotsEnabled() {
				var snap *model.IdentitySnapshot
				snap, entry.err = model.ResolveVerifiedIdentitySnapshot(ctx, key.token, key.ephemeral)
				if entry.err == nil {
					actor = snap.Principal
				}
			} else {
				actor, entry.err = model.ResolveProjectPrincipal(model.CoreDB().WithContext(ctx), key.token, time.Now())
			}
			if entry.err == nil && (actor.ProjectID != key.project || actor.ActorUserID != key.actor) {
				entry.err = model.ErrProjectForbidden
			}
		}
		if key.token > 0 && key.project == 0 {
			var token model.Token
			entry.err = model.CoreDB().WithContext(ctx).Select("id", "status", "expired_time", "removal_operation_id").Where("user_id = ?", key.user).First(&token, key.token).Error
			if entry.err == nil {
				entry.err = model.ValidateSessionTokenState(&token, "")
			}
		}
		if entry.err == nil {
			entry.job, entry.err = model.ReadMediaJobProgress(ctx, job, key.user, principal)
		}
		close(entry.ready)
		time.AfterFunc(min(300*time.Millisecond, videoWaitInterval/2), func() { mediaReads.CompareAndDelete(key, entry) })
	}
	return entry.job, entry.err
}

func mediaReadRevoked(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, model.ErrInvalidAPIKey) || errors.Is(err, model.ErrProjectForbidden) || errors.Is(err, model.ErrTokenAccessInactive) || errors.Is(err, model.ErrProjectAccessSuspended) || errors.Is(err, model.ErrTokenDisabled) || errors.Is(err, model.ErrTokenExpired)
}

func loadAuthorizedMedia(c *gin.Context) (*model.MediaJob, bool) {
	id := c.Param("id")
	job, err := model.GetMediaJobByPublicIDAndUser(id, c.GetInt("id"), model.RequestResourcePrincipal(c))
	if err != nil {
		writeMediaJobLookupError(c, err, id)
		return nil, false
	}
	if !authorizeMediaJobTokenAccess(c, job.ModelName) || !authorizeEphemeralVideoJobRead(c, job) {
		return nil, false
	}
	return job, true
}

func mediaView(c *gin.Context, job *model.MediaJob, include bool) dto.MediaJobObject {
	if job.Kind == model.MediaJobKindVideo && strings.HasPrefix(c.Request.URL.Path, "/v1/videos") {
		return videoJobView(c.Request.Context(), *job, include, time.Now())
	}
	views, _ := mediaJobViews(c.Request.Context(), []model.MediaJob{*job}, include, time.Now())
	return views[0]
}

func mediaReceiptHeaders(c *gin.Context, job *model.MediaJob) {
	base := "/v1/media/jobs/"
	if job.Kind == model.MediaJobKindVideo {
		base = "/v1/videos/"
	}
	// A failed wait does not make a paid operation replayable.
	c.Header(httperr.HeaderShouldRetry, "false")
	c.Header("Location", base+job.PublicID)
	c.Header("X-Lazu-Media-Job-Id", job.PublicID)
	if job.Reused {
		c.Header("Idempotency-Replayed", "true")
	}
	if !videoJobFinished(job) {
		c.Header("X-Lazu-Action", "poll")
		c.Header("Retry-After", "5")
	}
}

func deliverSubmission(c *gin.Context, job *model.MediaJob, p mediaPreference) {
	mediaReceiptHeaders(c, job)
	if p.async {
		obj := job.ToDTO(false)
		if job.Kind == model.MediaJobKindVideo {
			obj.Object = "video"
		}
		c.JSON(http.StatusAccepted, obj)
		return
	}
	deadline := time.Now().Add(p.wait)
	for !videoJobFinished(job) {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			// A synchronous request stays synchronous, even on timeout. The
			// Location header and job id allow the caller to pick up this job.
			writeControlPlaneReadError(c, types.ErrorCodeUpstreamTimeout)
			return
		}
		next := waitForVideoJob(c.Request.Context(), job, remaining, func() (*model.MediaJob, error) { return reloadMediaJob(c, job) })
		if c.Request.Context().Err() != nil {
			return
		}
		if next == nil {
			writeControlPlaneReadError(c, types.ErrorCodeInvalidAPIKey)
			return
		}
		job = next
	}
	c.Writer.Header().Del("Retry-After")
	c.Writer.Header().Del("X-Lazu-Action")
	if job.Status != model.MediaJobStatusSucceeded {
		if job.ErrorCode == string(types.ErrorCodePromptBlocked) {
			writeControlPlaneReadError(c, types.ErrorCodePromptBlocked)
			return
		}
		writeControlPlaneReadError(c, types.ErrorCodeBadResponseBody)
		return
	}
	if job.Kind == model.MediaJobKindVideo {
		c.PureJSON(http.StatusOK, mediaView(c, job, false))
		return
	}
	writeManagedResult(c, job)
}

func GetMediaJobContent(c *gin.Context) {
	job, ok := loadAuthorizedMedia(c)
	if !ok {
		return
	}
	index, err := strconv.Atoi(c.DefaultQuery("index", "0"))
	if err != nil || index < 0 {
		writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest, types.D{"field": "index", "reason": "invalid output index"})
		return
	}
	if op := job.OperationInfo(); op != nil && len(op.Files) > index {
		job.ArtifactFileID = op.Files[index].FileID
	} else if index != 0 {
		writeMediaJobArtifactLookupError(c, gorm.ErrRecordNotFound, "")
		return
	}
	writeMediaContent(c, job)
}
func GetMediaJobResult(c *gin.Context) {
	job, ok := loadAuthorizedMedia(c)
	if !ok {
		return
	}
	if job.Status != model.MediaJobStatusSucceeded {
		writeControlPlaneReadError(c, types.ErrorCodeStateConflict)
		return
	}
	if job.Kind == model.MediaJobKindVideo || job.OperationInfo() == nil {
		c.PureJSON(http.StatusOK, mediaView(c, job, false))
		return
	}
	writeManagedResult(c, job)
}
func RequestMediaJobCancellation(c *gin.Context) {
	job, ok := loadAuthorizedMedia(c)
	if !ok {
		return
	}
	if !videoJobFinished(job) {
		now := time.Now()
		if err := job.RequestCancellation(now); err != nil {
			writeInternalControlPlaneError(c, err)
			return
		}
		job.CancelRequestedAt = now.Unix()
	}
	c.JSON(http.StatusOK, job.ToDTO(false))
}

// Render the same authorized files and committed customer charge for a
// submission waiter and a later read. Never reprice a replay.
func writeManagedResult(c *gin.Context, job *model.MediaJob) {
	charge := model.MediaJobChargedAmount(*job)
	service.AttachCostHeaders(c, billing.QuoteResult{TotalMicrousd: charge})
	if job.Kind == model.MediaJobKindAudio {
		writeMediaContent(c, job)
		return
	}
	op := job.OperationInfo()
	if op == nil || len(op.Files) == 0 {
		writeControlPlaneReadError(c, types.ErrorCodeStateConflict)
		return
	}
	ids := make([]string, len(op.Files))
	for i, item := range op.Files {
		ids[i] = item.FileID
	}
	files, err := model.GetFilesByIDs(ids)
	if err != nil {
		writeInternalControlPlaneError(c, err)
		return
	}
	now := time.Now()
	type resultImage struct {
		model.ImageDetails
		Size string `json:"size,omitempty"`
		Data string `json:"b64_json,omitempty"`
		URL  string `json:"url,omitempty"`
	}
	data := make([]resultImage, len(ids))
	var size int64
	for i, id := range ids {
		f, ok := files[id]
		if !ok || !jobOwnsFile(*job, f) {
			writeMediaJobArtifactLookupError(c, gorm.ErrRecordNotFound, id)
			return
		}
		if f.ExpiresAt != nil && *f.ExpiresAt > 0 && *f.ExpiresAt <= now.Unix() {
			writeControlPlaneReadError(c, types.ErrorCodeFileExpired, types.D{"field": "id", "file_id": id})
			return
		}
		item := op.Files[i]
		if item.HasSize {
			data[i].Size = fmt.Sprintf("%dx%d", item.Width, item.Height)
		}
		if err := item.OpenDetails(f, &data[i].ImageDetails); err != nil {
			writeControlPlaneReadError(c, types.ErrorCodeFileStorageFailed, types.D{"operation": "verify"})
			return
		}
		if op.Format == "b64_json" || (op.Format == "" && item.Inline) {
			size += f.Bytes
			if size > 64<<20 || f.Bytes < 1 {
				writeControlPlaneReadError(c, types.ErrorCodeStateConflict)
				return
			}
			raw, ok := readManagedFile(c, f, item)
			if !ok {
				return
			}
			data[i].Data = base64.StdEncoding.EncodeToString(raw)
		} else {
			link, ok := service.SignFileLink(c.Request.Context(), &f, service.FileLinkTTL, now)
			if !ok {
				// Storage without a signer can still serve the controlled
				// resource using the original principal's Authorization.
				link.URL = "/v1/media/jobs/" + job.PublicID + "/content?index=" + strconv.Itoa(i)
			}
			data[i].URL = link.URL
		}
	}
	created := op.Created
	if created <= 0 {
		created = job.CreatedAt.Unix()
	}
	// Managed clients have always received both counters, including zeros.
	usage := struct {
		dto.Usage
		Input  int `json:"input_tokens"`
		Output int `json:"output_tokens"`
	}{Input: op.InputTokens, Output: op.OutputTokens}
	if op.ImageUsage != nil {
		usage.Usage = *op.ImageUsage
	}
	count := len(data)
	usage.GeneratedImages = &count
	if usage.TotalTokens == 0 {
		usage.TotalTokens = op.InputTokens + op.OutputTokens
	}
	usage.Cost = charge.Dollars()
	c.PureJSON(http.StatusOK, gin.H{"created": created, "data": data, "usage": usage})
}

// Check file length and digest before committing a binary response.
func readManagedFile(c *gin.Context, f model.File, item model.MediaOutput) ([]byte, bool) {
	if f.Bytes < 1 || f.Bytes > 64<<20 || f.Bytes != item.Bytes || f.MimeType != item.MIME {
		writeControlPlaneReadError(c, types.ErrorCodeFileStorageFailed, types.D{"operation": "verify"})
		return nil, false
	}
	if raw := service.TakeInlineDelivery(c.Request.Context(), f.ID); int64(len(raw)) == f.Bytes && fmt.Sprintf("%x", sha256.Sum256(raw)) == item.SHA256 {
		return raw, true
	}
	store, err := service.EnsureUserFileStorageClient()
	if err != nil {
		writeControlPlaneReadError(c, types.ErrorCodeStorageNotConfigured)
		return nil, false
	}
	body, err := store.Get(c.Request.Context(), f.StorageKey)
	if err != nil {
		writeControlPlaneReadError(c, types.ErrorCodeFileStorageFailed, types.D{"operation": "download"})
		return nil, false
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, f.Bytes+1))
	if err != nil || int64(len(raw)) != f.Bytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != item.SHA256 {
		writeControlPlaneReadError(c, types.ErrorCodeFileStorageFailed, types.D{"operation": "verify"})
		return nil, false
	}
	return raw, true
}
