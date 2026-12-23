package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/service"
	"gorm.io/gorm"
)

type MediaJobPollerTask struct{}

func NewMediaJobPollerTask() *MediaJobPollerTask {
	return &MediaJobPollerTask{}
}

func (t *MediaJobPollerTask) Name() string {
	return "media_job_poller"
}

func (t *MediaJobPollerTask) Interval() time.Duration {
	return time.Duration(max(1, common.GetEnvOrDefault("MEDIA_JOB_WORKER_INTERVAL_SECONDS", 2))) * time.Second
}

func (t *MediaJobPollerTask) Run(ctx context.Context) error {
	if !common.GetEnvOrDefaultBool("MEDIA_JOB_WORKER_ENABLED", true) {
		return nil
	}
	limit := common.GetEnvOrDefault("MEDIA_JOB_WORKER_BATCH_SIZE", 20)
	lease := time.Duration(common.GetEnvOrDefault("MEDIA_JOB_CLAIM_LEASE_SECONDS", 300)) * time.Second
	slots := max(1, min(16, common.GetEnvOrDefault("MEDIA_JOB_WORKER_CONCURRENCY", 4)))
	// SQLite cannot run competing write transactions for file and quota records.
	if model.CoreDB() != nil && model.CoreDB().Dialector.Name() == "sqlite" {
		slots = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	if lease < time.Second {
		lease = 5 * time.Minute
	}
	for limit > 0 && ctx.Err() == nil {
		n := min(limit, slots)
		jobs, err := model.ClaimRunnableMediaJobs(time.Now().UTC(), n, lease)
		if err != nil {
			return err
		}
		var wg sync.WaitGroup
		for _, job := range jobs {
			wg.Go(func() {
				if err := ProcessMediaJob(ctx, job); err != nil {
					common.SysLog(fmt.Sprintf("media job %s processing error: %T", job.PublicID, err))
				}
			})
		}
		wg.Wait()
		if len(jobs) < n {
			break
		}
		limit -= n
	}
	return nil
}

func ProcessMediaJob(ctx context.Context, job model.MediaJob) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	now := time.Now().UTC()
	// A claim fences the original submitter. Every generation POST requires
	// a durable transition out of reserved, so this particular crash window
	// has no provider side effect to look up or wait for.
	if op := job.OperationInfo(); job.Attempts > 0 && op != nil && op.Phase == "reserved" && op.SubmittedAt == 0 && op.Dispatch == nil && job.UpstreamJobID == "" && job.ArtifactFileID == "" && job.ArtifactURL == "" {
		return failMediaJob(job, "submission_interrupted", "The operation was not submitted.", now)
	}
	if capture.Enabled() && capture.From(ctx) == nil && job.RequestID != "" && job.Attempts > 0 && job.ArtifactFileID == "" {
		token := 0
		if job.TokenID != nil {
			token = *job.TokenID
		}
		session, err := capture.Current().Start(capture.Ref{ID: job.RequestID, Project: job.ProjectID, Actor: job.ActorID(), Token: token, Started: job.CreatedAt.Unix(), Part: job.Attempts})
		if err != nil {
			common.IncrementOperationalCounter("capture.worker_failed")
			if capture.Current().Durable() && !errors.Is(err, capture.ErrGone) {
				return job.Reschedule(now.Add(time.Minute))
			}
		}
		if session != nil {
			session.MediaResults()
			defer session.End()
			ctx = capture.WithSession(ctx, session)
		}
	}
	if op := job.OperationInfo(); op != nil && job.CancelRequestedAt > 0 && job.UpstreamJobID != "" && op.CancelPath != "" && op.CancelSentAt == 0 && op.Phase == "accepted" && job.ArtifactFileID == "" && job.ArtifactURL == "" && !mediaJobProviderArtifactRecovery(job) {
		if err := forwardMediaCancellation(ctx, &job, op, now); err != nil {
			return err
		}
	}
	if op := job.OperationInfo(); op != nil && job.Kind != model.MediaJobKindVideo {
		if op.Phase != "stored" && len(op.Files) > 0 && (job.Attempts >= 5 || op.StatusPath == "" || job.UpstreamJobID == "" && op.LookupPath == "") {
			op.Phase = "stored"
			if err := job.OperationCheckpoint(op, "", false); err != nil {
				return err
			}
			common.IncrementOperationalCounter("media.partial")
		}
		if op.Phase != "stored" || len(op.Files) == 0 {
			return pollManagedMedia(ctx, job, op, now)
		}
		job.ArtifactFileID = op.Files[0].FileID
	}
	if job.ArtifactFileID != "" {
		retryArtifact := model.MediaJobRetriesArtifact(job)
		file, err := model.GetFileByIDAndOwner(job.ArtifactFileID, job.UserID, job.ResourcePrincipal())
		if err != nil {
			code := "artifact_file_not_found"
			message := "artifact file not found"
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				code = "artifact_file_lookup_failed"
				message = "File verification failed."
			}
			return failMediaJob(job, code, message, now)
		}
		costSnapshot := job.CostSnapshot
		if !retryArtifact {
			if err := job.Renew(time.Now(), time.Minute); err != nil {
				return err
			}
			billingResult, err := model.SettleMediaJobBilling(job, now)
			if err != nil {
				if (job.Kind == model.MediaJobKindVideo || job.OperationInfo() != nil) && !permanentMediaJobBillingError(err) {
					return rescheduleCompletedVideoArtifact(job, now, "billing", err)
				}
				return failMediaJobBilling(job, err, now)
			}
			if job.Kind == model.MediaJobKindVideo {
				alertVideoRequoteCapped(ctx, job, billingResult)
				alertVideoReferenceUnpriced(ctx, job, billingResult)
			}
			costSnapshot = billingResult.CostSnapshot
			defer model.ReleaseMediaJobSpendBudgetReservation(job)
		}
		if err := job.Complete(model.CompleteMediaJobInput{
			ArtifactFileID: file.ID,
			CostSnapshot:   costSnapshot,
			Now:            now,
		}); err != nil {
			if errors.Is(err, model.ErrMediaJobAlreadyCompleted) {
				return nil
			}
			return err
		}
		if job.Kind == model.MediaJobKindVideo || job.OperationInfo() != nil {
			if err := model.RecordMediaJobProviderSuccess(job, now); err != nil {
				common.SysLog(fmt.Sprintf("video job %s: failed to record delivered outcome: %v", job.PublicID, err))
			}
		}
		return nil
	}
	if job.Kind == model.MediaJobKindVideo &&
		(job.UpstreamJobID != "" || mediaJobProviderExecution(job)) {
		return processUpstreamVideoJob(ctx, job, now)
	}
	if job.ArtifactURL != "" {
		return completeMediaJobFromURL(ctx, job, now)
	}
	return failMediaJob(job, "provider_not_implemented", "media provider execution is not implemented yet", now)
}

func mediaJobProviderExecution(job model.MediaJob) bool {
	return model.MediaJobProviderExecuted(job)
}

func completeMediaJobFromURL(ctx context.Context, job model.MediaJob, now time.Time) error {
	retryArtifact := model.MediaJobRetriesArtifact(job)
	if retryArtifact && job.Attempts > videoProviderMaxAttempts {
		return failMediaJob(job, "artifact_retry_exhausted", "image artifact retrieval timed out", now)
	}
	if !retryArtifact && model.MediaJobBillingReservationAmount(job) <= 0 {
		if err := model.CheckMediaJobBillingBeforeArtifactFetch(job, now); err != nil {
			return failMediaJobBilling(job, err, now)
		}
	}
	if !retryArtifact {
		defer model.ReleaseMediaJobSpendBudgetReservation(job)
	}

	resp, err := service.DownloadWithContext(ctx, job.ArtifactURL, "media_job_artifact")
	if err != nil {
		if retryArtifact {
			return rescheduleMediaArtifact(job, now, "download", err)
		}
		return failMediaJob(job, "artifact_download_failed", "File retrieval failed.", now)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		err := fmt.Errorf("artifact download returned status %d", resp.StatusCode)
		if retryArtifact && retryableMediaArtifactStatus(resp.StatusCode) {
			return rescheduleMediaArtifact(job, now, "download", err)
		}
		return failMediaJob(job, "artifact_download_failed", "File retrieval failed.", now)
	}
	maxSize := constant.MaxFileDownloadMB
	if maxSize <= 0 {
		maxSize = 20
	}
	maxBytes := int64(maxSize * 1024 * 1024)
	reader := io.LimitReader(resp.Body, maxBytes+1)
	data, err := io.ReadAll(reader)
	if err != nil {
		if retryArtifact {
			return rescheduleMediaArtifact(job, now, "download", err)
		}
		return failMediaJob(job, "artifact_download_failed", "File retrieval failed.", now)
	}
	if int64(len(data)) > maxBytes {
		return failMediaJob(job, "artifact_too_large", fmt.Sprintf("artifact exceeds maximum allowed size: %dMB", maxSize), now)
	}
	mimeType := mediaJobArtifactMime(resp, data, job.ArtifactURL)
	var verified model.MediaOutput
	if job.Kind == model.MediaJobKindImage {
		output, e := service.VerifyImageArtifact(ctx, data)
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if retryArtifact && errors.Is(e, service.ErrMediaArtifactUnavailable) {
				return rescheduleMediaArtifact(job, now, "verify", e)
			}
			return failMediaJob(job, "artifact_invalid", "Image verification failed.", now)
		}
		mimeType = output.MIME
		verified = output
	}
	if err := job.Renew(time.Now(), time.Minute); err != nil {
		return err
	}
	file, err := service.StoreMediaJobArtifact(ctx, job, data, mimeType, job.ArtifactURL, now)
	if err != nil {
		if retryArtifact {
			return rescheduleMediaArtifact(job, now, "storage", err)
		}
		return failMediaJob(job, "artifact_storage_failed", "File storage failed.", now)
	}
	capture.RecordFile(ctx, 0, file.ID, mimeType, verified.SHA256, file.Bytes, verified.Width, verified.Height, file.ExpiresAt)
	costSnapshot := job.CostSnapshot
	if !retryArtifact {
		if err := job.Renew(time.Now(), time.Minute); err != nil {
			cleanupMediaJobArtifact(ctx, file)
			return err
		}
		billingResult, err := model.SettleMediaJobBilling(job, now)
		if err != nil {
			cleanupMediaJobArtifact(ctx, file)
			if errors.Is(err, model.ErrMediaJobAlreadyCompleted) || errors.Is(err, model.ErrMediaJobLeaseLost) {
				return nil
			}
			return failMediaJobBilling(job, err, now)
		}
		costSnapshot = billingResult.CostSnapshot
	}
	if err := job.Complete(model.CompleteMediaJobInput{
		ArtifactFileID: file.ID,
		ArtifactURL:    job.ArtifactURL,
		CostSnapshot:   costSnapshot,
		Now:            now,
	}); err != nil {
		cleanupMediaJobArtifact(ctx, file)
		if errors.Is(err, model.ErrMediaJobAlreadyCompleted) {
			return nil
		}
		return err
	}
	return nil
}

func retryableMediaArtifactStatus(statusCode int) bool {
	return statusCode == http.StatusRequestTimeout ||
		statusCode == http.StatusTooEarly ||
		statusCode == http.StatusTooManyRequests ||
		statusCode >= http.StatusInternalServerError
}

func rescheduleMediaArtifact(job model.MediaJob, now time.Time, stage string, cause error) error {
	if err := job.Reschedule(now.Add(videoProviderPollInterval)); err != nil {
		return err
	}
	common.SysLog(fmt.Sprintf("media job %s artifact %s retry: %T", job.PublicID, stage, cause))
	return nil
}

func failMediaJobBilling(job model.MediaJob, err error, now time.Time) error {
	code := "media_billing_failed"
	if errors.Is(err, model.ErrSpendBudgetExceeded) {
		code = "spend_budget_exceeded"
	} else if errors.Is(err, model.ErrMediaJobPriceNotConfigured) {
		code = "media_price_not_configured"
	} else if errors.Is(err, model.ErrMediaJobDurationRequired) {
		code = "media_duration_required"
	}
	return failMediaJob(job, code, "The operation could not be settled.", now)
}

func failMediaJob(job model.MediaJob, code, message string, now time.Time) error {
	return finishMediaFailure(job, code, message, now, false)
}
func failMediaProviderJob(job model.MediaJob, code, message string, now time.Time) error {
	return finishMediaFailure(job, code, message, now, true)
}

// Never publish a failed task while its financial hold is unresolved.
func finishMediaFailure(job model.MediaJob, code, message string, now time.Time, provider bool) error {
	if err := job.Renew(time.Now(), time.Minute); err != nil {
		return err
	}
	if err := model.RefundMediaJobBillingReservation(job, now); err != nil && !errors.Is(err, model.ErrMediaJobBillingReservationUnverified) {
		return err
	}
	if err := job.Fail(code, message, now, provider); err != nil {
		return err
	}
	model.RecordMediaJobFailureLog(job.ID, now)
	return nil
}

func cleanupMediaJobArtifact(ctx context.Context, file *model.File) {
	if err := service.DeleteMediaJobArtifact(ctx, file); err != nil {
		common.SysLog(fmt.Sprintf("failed to clean up media job artifact %s after billing failure: %T", file.ID, err))
	}
}

func mediaJobArtifactMime(resp *http.Response, data []byte, rawURL string) string {
	contentType := ""
	if resp != nil {
		contentType = strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	}
	if contentType == "" || contentType == "application/octet-stream" {
		if len(data) > 0 {
			contentType = http.DetectContentType(data)
		}
	}
	if contentType != "" && contentType != "application/octet-stream" &&
		strings.Contains(contentType, "/") {
		return contentType
	}
	filename := rawURL
	if parsed, err := url.Parse(rawURL); err == nil {
		filename = parsed.Path
	}
	if ext := path.Ext(filename); ext != "" {
		if guessed := mime.TypeByExtension(ext); guessed != "" {
			return strings.TrimSpace(strings.Split(guessed, ";")[0])
		}
	}
	return "application/octet-stream"
}

func pollManagedMedia(ctx context.Context, job model.MediaJob, op *model.MediaOperation, now time.Time) error {
	if now.Sub(job.CreatedAt) >= 24*time.Hour || job.Attempts > 720 {
		common.IncrementOperationalCounter("media.receipt.expired")
		return failMediaJob(job, "receipt_unverified", "Generation could not be confirmed. The hold has been released.", now)
	}
	delay := min(2*time.Minute, time.Duration(1<<min(7, job.Attempts))*time.Second)
	retry := func() error { return job.AwaitReceipt(now, "submission_unverified", now.Add(delay)) }
	endpoint, err := service.MediaTaskEndpoint(op, job.UpstreamJobID, job.PublicID)
	if err != nil {
		return job.AwaitReceipt(now, "submission_unverified", now.Add(15*time.Minute))
	}
	ch, err := loadMediaJobChannel(job)
	if err != nil {
		return retry()
	}
	key, err := mediaJobProviderKey(job, ch)
	if err != nil || key == "" {
		return retry()
	}
	client, err := videoProviderHTTPClient(ch, endpoint, true)
	if err != nil {
		return retry()
	}
	bounded, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(bounded, http.MethodGet, endpoint, nil)
	if err != nil {
		return retry()
	}
	req.Header.Set("Authorization", "Bearer "+key)
	clientCopy := *client
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := capture.Do(&clientCopy, req)
	if err != nil {
		return retry()
	}
	if err = service.AcceptMediaResult(bounded, &job, resp, false); err != nil {
		if saved := job.OperationInfo(); saved != nil && len(saved.Files) > 0 && !errors.Is(err, model.ErrMediaJobLeaseLost) {
			return retry()
		}
		switch {
		case errors.Is(err, model.ErrMediaJobLeaseLost):
			return err
		case errors.Is(err, service.ErrMediaCanceled):
			return failMediaJob(job, "generation_canceled", "The upstream confirmed cancellation.", now)
		case errors.Is(err, service.ErrMediaPromptBlocked):
			return failMediaJob(job, "prompt_blocked", "The model blocked the prompt.", now)
		case errors.Is(err, service.ErrMediaGenerationFailed), errors.Is(err, service.ErrMediaArtifactInvalid):
			return failMediaProviderJob(job, "generation_failed", "The generation produced no usable media.", now)
		default:
			return retry()
		}
	}
	if updated := job.OperationInfo(); updated != nil && updated.Phase == "stored" && len(updated.Files) > 0 {
		return ProcessMediaJob(ctx, job)
	}
	if op.ImageProtocol == model.MediaImageNested || op.ImageProtocol == model.MediaImageFixed {
		delay = min(delay, 5*time.Second)
	}
	return job.Reschedule(now.Add(delay))
}

// Cancellation is optional and limited to a provider's documented DELETE
// operation. Persist the attempt first. Acknowledging the request (even a
// 2xx) is not a terminal outcome. The ordinary status GET decides the hold.
func forwardMediaCancellation(ctx context.Context, job *model.MediaJob, op *model.MediaOperation, now time.Time) error {
	bound := *op
	bound.StatusPath = op.CancelPath
	endpoint, err := service.MediaTaskEndpoint(&bound, job.UpstreamJobID, "")
	if err != nil {
		return nil
	}
	channel, err := loadMediaJobChannel(*job)
	if err != nil {
		return nil
	}
	key, err := mediaJobProviderKey(*job, channel)
	if err != nil || key == "" {
		return nil
	}
	client, err := videoProviderHTTPClient(channel, endpoint, true)
	if err != nil {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(bounded, http.MethodDelete, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+key)
	once := *client
	once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	op.CancelSentAt = now.Unix()
	if err := job.OperationCheckpoint(op, "", false); err != nil {
		return err
	}
	resp, err := capture.Do(&once, req)
	if err != nil {
		common.IncrementOperationalCounter("media.cancel_unconfirmed")
		return nil
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		common.IncrementOperationalCounter("media.cancel_unconfirmed")
	}
	return nil
}
