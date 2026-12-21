package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/relay/channel/video"
	"github.com/lazu-ai/lazu/internal/service"
	"gorm.io/gorm"
)

const (
	videoProviderPollInterval  = 10 * time.Second
	videoIndeterminateInterval = 5 * time.Minute
	videoProviderMaxAttempts   = 180
	videoProviderResponseLimit = int64(2 << 20)
)

var errVideoProviderConfiguration = errors.New("video provider configuration is incomplete")

type videoProviderPollError struct {
	StatusCode int
}

func (err *videoProviderPollError) Error() string {
	return fmt.Sprintf("video status returned %d", err.StatusCode)
}

type videoArtifactDownloadError struct {
	StatusCode int
	Permanent  bool
	Message    string
}

func (err *videoArtifactDownloadError) Error() string {
	return err.Message
}

type videoProviderPollResult struct {
	ArtifactURL string
	ErrorCode   string
	State       string
	Facts       *dto.VideoFacts
}

func processUpstreamVideoJob(ctx context.Context, job model.MediaJob, now time.Time) error {
	artifactRecovery := mediaJobProviderArtifactRecovery(job)
	if artifactRecovery || strings.TrimSpace(job.ArtifactURL) != "" {
		channel, err := loadMediaJobChannel(job)
		if err != nil {
			return failMediaJob(job, "video_channel_unavailable", "Video recovery is unavailable.", now)
		}
		return completeUpstreamVideoJob(ctx, job, channel, job.ArtifactURL, now)
	}
	if mediaJobProviderSubmissionIndeterminate(job) &&
		strings.TrimSpace(job.UpstreamJobID) == "" &&
		strings.TrimSpace(job.ArtifactURL) == "" {
		if job.Attempts > videoProviderMaxAttempts || (!job.CreatedAt.IsZero() && now.Sub(job.CreatedAt) > 24*time.Hour) {
			common.IncrementOperationalCounter("media.receipt.expired")
			return failMediaJob(job, "video_generation_timeout", "video generation timed out", now)
		}
		op := job.OperationInfo()
		if op != nil && op.LookupPath != "" {
			err := lookupVideoReceipt(ctx, &job, op)
			if err == nil || errors.Is(err, model.ErrMediaJobLeaseLost) {
				return err
			}
			return job.AwaitReceipt(now, "submission_unverified", now.Add(min(videoIndeterminateInterval, time.Second<<min(job.Attempts, 9))))
		}
		return job.Reschedule(now.Add(videoIndeterminateInterval))
	}
	channel, err := loadMediaJobChannel(job)
	if err != nil {
		return failMediaJob(job, "video_channel_unavailable", "Video recovery is unavailable.", now)
	}
	result, err := pollVideoProvider(ctx, job, channel)
	if err != nil {
		if errors.Is(err, errVideoProviderConfiguration) {
			if job.Attempts > videoProviderMaxAttempts {
				return failMediaJob(job, "video_provider_configuration_invalid", "Video recovery is unavailable.", now)
			}
			if rescheduleErr := job.Reschedule(now.Add(videoIndeterminateInterval)); rescheduleErr != nil {
				return rescheduleErr
			}
			common.SysLog(fmt.Sprintf("video job %s waiting for provider configuration: %T", job.PublicID, err))
			return nil
		}
		var providerErr *videoProviderPollError
		if errors.As(err, &providerErr) && isPermanentVideoProviderPollStatus(providerErr.StatusCode) {
			return failMediaProviderJob(job, "video_provider_poll_rejected", providerErr.Error(), now)
		}
		if job.Attempts > videoProviderMaxAttempts {
			return failMediaProviderJob(job, "video_generation_timeout", "video generation timed out", now)
		}
		if rescheduleErr := job.Reschedule(now.Add(videoProviderPollInterval)); rescheduleErr != nil {
			return rescheduleErr
		}
		common.SysLog(fmt.Sprintf("video job %s polling error: %T", job.PublicID, err))
		return nil
	}
	switch result.State {
	case model.MediaJobStatusFailed:
		if result.ErrorCode == "generation_canceled" {
			return failMediaJob(job, "generation_canceled", "The upstream confirmed cancellation.", now)
		}
		code := result.ErrorCode
		if code == "" {
			code = "video_provider_failed"
		}
		return failMediaProviderJob(job, code, "The upstream generation did not complete.", now)
	case model.MediaJobStatusSucceeded:
		recoveryJob, err := persistVideoArtifactRecovery(job, result.ArtifactURL, result.Facts, now)
		if err != nil {
			if rescheduleErr := job.Reschedule(now.Add(videoProviderPollInterval)); rescheduleErr != nil {
				return fmt.Errorf("persist completed video recovery: %w; reschedule: %v", err, rescheduleErr)
			}
			return fmt.Errorf("persist completed video recovery: %w", err)
		}
		return completeUpstreamVideoJob(ctx, recoveryJob, channel, recoveryJob.ArtifactURL, now)
	default:
		if job.Attempts > videoProviderMaxAttempts {
			return failMediaProviderJob(job, "video_generation_timeout", "video generation timed out", now)
		}
		return job.Reschedule(now.Add(videoProviderPollInterval))
	}
}

func mediaJobProviderSubmissionIndeterminate(job model.MediaJob) bool {
	var snapshot map[string]any
	if common.Unmarshal(job.RequestSnapshot, &snapshot) != nil {
		return false
	}
	reason, _ := snapshot[model.MediaJobProviderSubmissionIndeterminateSnapshotKey].(string)
	return strings.TrimSpace(reason) != ""
}

func mediaJobProviderArtifactRecovery(job model.MediaJob) bool {
	var snapshot map[string]any
	if common.Unmarshal(job.RequestSnapshot, &snapshot) != nil {
		return false
	}
	recovery, _ := snapshot[model.MediaJobProviderArtifactRecoverySnapshotKey].(bool)
	return recovery
}

// persistVideoArtifactRecovery records a completed upstream job before its
// artifact is fetched, with the facts the provider reported, so a download
// or billing retry neither re-polls nor loses the reported dimensions.
func persistVideoArtifactRecovery(job model.MediaJob, artifactURL string, facts *dto.VideoFacts, now time.Time) (model.MediaJob, error) {
	var snapshot map[string]any
	if err := common.Unmarshal(job.RequestSnapshot, &snapshot); err != nil {
		return job, err
	}
	snapshot[model.MediaJobProviderArtifactRecoverySnapshotKey] = true
	if _, ok := snapshot["_artifact_recovery_attempt"]; !ok {
		snapshot["_artifact_recovery_attempt"] = job.Attempts
	}
	snapshotBody, err := common.Marshal(snapshot)
	if err != nil {
		return job, err
	}
	requestSnapshot := model.JSONValue(snapshotBody)
	if facts != nil && !facts.IsZero() {
		requestSnapshot, err = model.SnapshotWithVideoFacts(requestSnapshot, model.MediaJobProviderFactsSnapshotKey, *facts)
		if err != nil {
			return job, err
		}
	}
	updated, err := model.UpdateMediaJobSubmission(job.ID, job.UserID, model.UpdateMediaJobSubmissionInput{
		ClaimAttempt: job.Attempts, ClaimLock: job.LockedAt,
		Provider:        job.Provider,
		ChannelID:       job.ChannelID,
		RequestSnapshot: requestSnapshot,
		CostSnapshot:    job.CostSnapshot,
		ArtifactURL:     artifactURL,
		UpstreamJobID:   job.UpstreamJobID,
		ErrorCode:       job.ErrorCode,
		ErrorMessage:    job.ErrorMessage,
		Now:             now,
	})
	if err != nil {
		return job, err
	}
	return *updated, nil
}

func loadMediaJobChannel(job model.MediaJob) (*model.Channel, error) {
	if job.ChannelID == nil || *job.ChannelID <= 0 {
		return nil, fmt.Errorf("media job channel is missing")
	}
	return model.GetChannelById(*job.ChannelID, true)
}

// Recover only with a GET bound at submission. Never issue a second
// generation, even when the gateway advertises idempotent POST support.
func lookupVideoReceipt(ctx context.Context, job *model.MediaJob, op *model.MediaOperation) error {
	endpoint, err := service.MediaTaskEndpoint(op, "", job.PublicID)
	if err != nil {
		return err
	}
	ch, err := loadMediaJobChannel(*job)
	if err != nil {
		return err
	}
	driver, bound, err := videoDriverFor(*job, ch)
	if err != nil {
		return err
	}
	if driver.Family() != dto.VideoFamilyGateway {
		return errVideoProviderConfiguration
	}
	request, err := driver.BuildStatus(bound, video.Job{UpstreamID: job.PublicID, Model: job.ModelName})
	if err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, body, err := service.DoVideoProviderRequest(bounded, http.MethodGet, endpoint, request.Headers, ch.GetSetting().Proxy)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return service.ErrMediaReceiptUnknown
	}
	receipt, err := driver.ParseSubmit(bound, body)
	if err != nil || receipt == nil || receipt.UpstreamID == "" {
		return service.ErrMediaReceiptUnknown
	}
	if _, err := service.MediaTaskEndpoint(op, receipt.UpstreamID, ""); err != nil {
		return err
	}
	op.Phase = "accepted"
	op.ConfirmReceipt()
	return job.OperationCheckpoint(op, receipt.UpstreamID, true)
}

// videoDriverFor resolves the family driver and the channel view a job's
// upstream calls need, with the credential the submission pinned.
func videoDriverFor(job model.MediaJob, channel *model.Channel) (video.Driver, video.Channel, error) {
	if channel == nil {
		return nil, video.Channel{}, fmt.Errorf("video channel is missing")
	}
	key, err := mediaJobProviderKey(job, channel)
	if err != nil {
		return nil, video.Channel{}, err
	}
	ch := video.Channel{
		Type:           channel.Type,
		BaseURL:        channel.GetBaseURL(),
		Key:            key,
		Settings:       channel.GetOtherSettings(),
		HeaderOverride: channel.GetHeaderOverride(),
	}
	// The submission pinned its family; a mapped model name must not send the
	// poll down another family's path. A job submitted before families were
	// pinned was sent by channel type alone, so it is polled the same way.
	if pinned := model.MediaJobVideoFamily(job); pinned != "" {
		ch.Settings.VideoFamily = pinned
	} else {
		ch.Settings.VideoFamily = video.LegacyFamily(channel.Type)
	}
	if op := job.OperationInfo(); op != nil && op.BoundOrigin != "" && ch.Settings.VideoFamily == dto.VideoFamilyGateway && strings.HasSuffix(op.StatusPath, "/v1/videos/{id}") {
		ch.BaseURL = op.BoundOrigin + strings.TrimSuffix(op.StatusPath, "/v1/videos/{id}")
	}
	driver, err := video.Select(ch, job.ModelName)
	if err != nil {
		return nil, ch, fmt.Errorf("%w: %v", errVideoProviderConfiguration, err)
	}
	return driver, ch, nil
}

func pollVideoProvider(ctx context.Context, job model.MediaJob, channel *model.Channel) (*videoProviderPollResult, error) {
	driver, ch, err := videoDriverFor(job, channel)
	if err != nil {
		return nil, err
	}
	original := video.Job{UpstreamID: job.UpstreamJobID, ArtifactURL: job.ArtifactURL, Model: job.ModelName}
	statusRequest, err := driver.BuildStatus(ch, original)
	if err != nil {
		if errors.Is(err, video.ErrConfiguration) {
			return nil, fmt.Errorf("%w: %v", errVideoProviderConfiguration, err)
		}
		return nil, err
	}
	response, body, err := service.DoVideoProviderRequest(ctx, http.MethodGet, statusRequest.URL, statusRequest.Headers, channel.GetSetting().Proxy)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, &videoProviderPollError{
			StatusCode: response.StatusCode,
		}
	}
	parsed, err := driver.ParseStatus(ch, original, body)
	if err != nil {
		return nil, err
	}
	return pollResultFromStatus(parsed), nil
}

// pollResultFromStatus maps a driver's state words onto the job states.
func pollResultFromStatus(status *video.StatusResult) *videoProviderPollResult {
	switch status.State {
	case video.StateSucceeded:
		return &videoProviderPollResult{State: model.MediaJobStatusSucceeded, ArtifactURL: status.ArtifactURL, Facts: status.Facts}
	case video.StateFailed:
		return &videoProviderPollResult{State: model.MediaJobStatusFailed, ErrorCode: status.ErrorCode}
	case video.StateCancelled:
		return &videoProviderPollResult{State: model.MediaJobStatusFailed, ErrorCode: "generation_canceled"}
	default:
		return &videoProviderPollResult{State: model.MediaJobStatusRunning}
	}
}

func isPermanentVideoProviderPollStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return true
	default:
		return false
	}
}

func completeUpstreamVideoJob(ctx context.Context, job model.MediaJob, channel *model.Channel, artifactURL string, now time.Time) error {
	if model.MediaJobBillingReservationAmount(job) <= 0 {
		if err := model.CheckMediaJobBillingBeforeArtifactFetch(job, now); err != nil {
			return failMediaJobBilling(job, err, now)
		}
	}

	driver, ch, err := videoDriverFor(job, channel)
	if err != nil {
		return failMediaJob(job, "video_channel_key_unavailable", "Video recovery is unavailable.", now)
	}
	download, err := driver.BuildDownload(ch, video.Job{UpstreamID: job.UpstreamJobID, ArtifactURL: job.ArtifactURL, Model: job.ModelName}, artifactURL)
	if err != nil {
		return failMediaJob(job, "artifact_download_url_invalid", "Video recovery is unavailable.", now)
	}
	digest := sha256.New()
	response, tmpFile, size, sniff, err := doVideoProviderDownloadToTempFile(ctx, download, channel, digest)
	if err != nil {
		var downloadErr *videoArtifactDownloadError
		if errors.As(err, &downloadErr) && downloadErr.Permanent {
			// A signed artifact URL can expire while the job is queued. Only
			// refresh the completed operation, never its generation request.
			if job.UpstreamJobID != "" && artifactURL != "" && (downloadErr.StatusCode == 401 || downloadErr.StatusCode == 403 || downloadErr.StatusCode == 404 || downloadErr.StatusCode == 410) {
				if updated, e := pollVideoProvider(ctx, job, channel); e == nil && updated.State == model.MediaJobStatusSucceeded && updated.ArtifactURL != "" && updated.ArtifactURL != artifactURL {
					if job, e = persistVideoArtifactRecovery(job, updated.ArtifactURL, updated.Facts, now); e != nil {
						return e
					}
				}
				return rescheduleCompletedVideoArtifact(job, now, "refresh", errors.New("video download link expired"))
			}
			return failMediaJob(job, "artifact_download_failed", "The generated file could not be retrieved.", now)
		}
		return rescheduleCompletedVideoArtifact(job, now, "download", err)
	}
	defer func() {
		name := tmpFile.Name()
		_ = tmpFile.Close()
		_ = os.Remove(name)
	}()
	mimeType := mediaJobArtifactMime(response, sniff, download.URL)
	if !service.IsSupportedMediaArtifactMIME(model.MediaJobKindVideo, mimeType) {
		return failMediaProviderJob(job, "video_artifact_invalid", "The result was not a readable video.", now)
	}
	width, height, seconds, err := service.ProbeTaskMedia(ctx, tmpFile.Name(), mimeType)
	if errors.Is(err, service.ErrMediaArtifactInvalid) {
		return failMediaProviderJob(job, "video_artifact_invalid", "The result was not a readable video.", now)
	}
	if err != nil {
		return rescheduleCompletedVideoArtifact(job, now, "verify", err)
	}
	file, err := service.StoreMediaJobArtifactFromReader(ctx, job, tmpFile, size, mimeType, download.URL, now)
	if err != nil {
		return rescheduleCompletedVideoArtifact(job, now, "storage", err)
	}
	output := model.MediaOutput{FileID: file.ID, Bytes: size, MIME: mimeType, Width: width, Height: height, SHA256: hex.EncodeToString(digest.Sum(nil))}
	capture.RecordFile(ctx, 0, file.ID, mimeType, output.SHA256, size, width, height, file.ExpiresAt)
	if err := job.CheckpointArtifact(output, seconds); err != nil {
		// Only a definite ownership conflict proves that this new, private
		// artifact was not attached. Leave ambiguous commits to retention.
		if errors.Is(err, model.ErrMediaJobAlreadyCompleted) || errors.Is(err, gorm.ErrRecordNotFound) {
			cleanupMediaJobArtifact(ctx, file)
		}
		return err
	}
	return ProcessMediaJob(ctx, job)
}

// alertVideoRequoteCapped tells the operator when a provider's report priced
// a job far above its hold. The job settled at the hold, so the customer was
// not overcharged, but the report is either a unit mix-up on the channel or
// a real cost the lane's price does not cover.
func alertVideoRequoteCapped(ctx context.Context, job model.MediaJob, result model.MediaJobBillingResult) {
	if !result.RequoteCapped {
		return
	}
	hold := fmt.Sprintf("$%.6f", result.CustomerCharge.Dollars())
	quoted := fmt.Sprintf("$%.6f", result.RequoteQuotedMicrousd.Dollars())
	// Settlement already logged the job; this is the operator's mail.
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	mail := common.Mail{
		Severity:  "ALERT",
		Source:    "video-billing",
		Title:     "视频结算超出预扣上限",
		Preheader: fmt.Sprintf("%s 按上游回报应收 %s，已按预扣 %s 结算", job.ModelName, quoted, hold),
		Lead:      "上游回报的计费数据把这条视频任务算成了预扣的两倍以上。为了不多收用户的钱，这次按预扣结算。请检查这个渠道回报的 cost 或 token 单位是否正确，以及这条通道的售价能否覆盖上游成本。",
		Blocks: []common.MailBlock{
			{Facts: []common.MailFact{
				{Label: "任务", Value: job.PublicID, Mono: true},
				{Label: "模型", Value: job.ModelName, Mono: true},
				{Label: "预扣（已结算）", Value: hold, Mono: true},
				{Label: "按回报重算", Value: quoted, Mono: true},
			}},
		},
	}
	// One mail per model every 6 hours: a misreporting channel repeats on
	// every job, and the settlement log keeps each one.
	if err := service.SendLeasedOpsMail(ctx, "video-requote-capped:"+job.ModelName, 6*time.Hour, "视频结算超出预扣上限", mail); err != nil {
		common.SysLog("video requote cap alert for " + job.PublicID + ": " + err.Error())
	}
}

// alertVideoReferenceUnpriced tells the operator when a job held for
// reference video but the provider reported neither a cost nor tokens, so it
// settled on the output alone and the reference input went unbilled.
func alertVideoReferenceUnpriced(ctx context.Context, job model.MediaJob, result model.MediaJobBillingResult) {
	if !result.ReferenceUnpriced || !common.RedisEnabled || common.RDB == nil {
		return
	}
	charged := fmt.Sprintf("$%.6f", result.CustomerCharge.Dollars())
	mail := common.Mail{
		Severity:  "ALERT",
		Source:    "video-billing",
		Title:     "参考视频没有计费回报",
		Preheader: fmt.Sprintf("%s 的任务带参考视频，上游没回报成本或 token，已按生成时长 %s 结算", job.ModelName, charged),
		Lead:      "这条视频任务带了参考视频，预扣时按模型允许的最长参考时长冻结了余额。上游完成后既没回报 cost 也没回报 token，无法知道参考视频的实际计费，所以只按生成时长向用户收费，参考视频部分没有收。请把这个模型的售价配成跟随上游成本（provider_cost_multiplier），或确认渠道会回报 cost。",
		Blocks: []common.MailBlock{
			{Facts: []common.MailFact{
				{Label: "任务", Value: job.PublicID, Mono: true},
				{Label: "模型", Value: job.ModelName, Mono: true},
				{Label: "已结算", Value: charged, Mono: true},
			}},
		},
	}
	if err := service.SendLeasedOpsMail(ctx, "video-reference-unpriced:"+job.ModelName, 6*time.Hour, "参考视频没有计费回报", mail); err != nil {
		common.SysLog("video reference alert for " + job.PublicID + ": " + err.Error())
	}
}

func permanentMediaJobBillingError(err error) bool {
	if errors.Is(err, model.ErrSpendBudgetExceeded) ||
		errors.Is(err, model.ErrMediaJobPriceNotConfigured) ||
		errors.Is(err, model.ErrMediaJobDurationRequired) ||
		errors.Is(err, model.ErrMediaJobBillingReservationUnverified) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "quota is not enough")
}

func rescheduleCompletedVideoArtifact(job model.MediaJob, now time.Time, stage string, err error) error {
	var progress struct {
		First int `json:"_artifact_recovery_attempt"`
	}
	_ = common.Unmarshal(job.RequestSnapshot, &progress)
	if job.Attempts-progress.First > videoProviderMaxAttempts {
		if stage == "billing" {
			return fmt.Errorf("media job %s settlement requires reconciliation: %w", job.PublicID, err)
		}
		return failMediaJob(job, "artifact_retry_exhausted", "video artifact recovery timed out", now)
	}
	if rescheduleErr := job.Reschedule(now.Add(videoProviderPollInterval)); rescheduleErr != nil {
		return rescheduleErr
	}
	common.SysLog(fmt.Sprintf("video job %s artifact %s error: %T", job.PublicID, stage, err))
	return nil
}

func doVideoProviderDownloadToTempFile(ctx context.Context, download *video.DownloadRequest, channel *model.Channel, digest io.Writer) (*http.Response, *os.File, int64, []byte, error) {
	if download == nil {
		return nil, nil, 0, nil, fmt.Errorf("video download request is missing")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, download.URL, nil)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	if download.Authenticated {
		for name, values := range download.Headers {
			for _, value := range values {
				request.Header.Add(name, value)
			}
		}
	}
	client, err := videoProviderHTTPClient(channel, download.URL, download.Authenticated)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	response, err := capture.Do(client, request)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, videoProviderResponseLimit))
		return nil, nil, 0, nil, &videoArtifactDownloadError{
			StatusCode: response.StatusCode,
			Permanent:  isPermanentVideoArtifactDownloadStatus(response.StatusCode),
			Message:    fmt.Sprintf("video download returned %d", response.StatusCode),
		}
	}
	maxSize := constant.MaxVideoDownloadMB
	if maxSize <= 0 {
		maxSize = 200
	}
	maxBytes := int64(maxSize) * 1024 * 1024
	tmpFile, err := os.CreateTemp("", "lazu-video-artifact-*")
	if err != nil {
		return nil, nil, 0, nil, err
	}
	cleanupTemp := func() {
		name := tmpFile.Name()
		_ = tmpFile.Close()
		_ = os.Remove(name)
	}
	written, err := io.Copy(io.MultiWriter(tmpFile, digest), io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		cleanupTemp()
		return nil, nil, 0, nil, err
	}
	if written > maxBytes {
		cleanupTemp()
		return nil, nil, 0, nil, &videoArtifactDownloadError{
			Permanent: true,
			Message:   fmt.Sprintf("video artifact exceeds maximum allowed size: %dMB", maxSize),
		}
	}
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		cleanupTemp()
		return nil, nil, 0, nil, err
	}
	sniff := make([]byte, 512)
	n, err := io.ReadFull(tmpFile, sniff)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		cleanupTemp()
		return nil, nil, 0, nil, err
	}
	sniff = sniff[:n]
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		cleanupTemp()
		return nil, nil, 0, nil, err
	}
	return response, tmpFile, written, sniff, nil
}

func isPermanentVideoArtifactDownloadStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusBadRequest,
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusGone:
		return true
	default:
		return false
	}
}

// videoProviderHTTPClient is the channel-aware client for one upstream call;
// the policy (proxy, SSRF filter, redirect origin) lives in service.
func videoProviderHTTPClient(channel *model.Channel, requestURL string, authenticated bool) (*http.Client, error) {
	if channel == nil {
		return nil, fmt.Errorf("video channel is missing")
	}
	return service.VideoUpstreamClient(channel.GetSetting().Proxy, requestURL, authenticated)
}

func mediaJobProviderKey(job model.MediaJob, channel *model.Channel) (string, error) {
	if channel == nil {
		return "", fmt.Errorf("video channel is missing")
	}
	var snapshot map[string]any
	if common.Unmarshal(job.RequestSnapshot, &snapshot) == nil {
		if encrypted, ok := snapshot[model.MediaJobProviderCredentialSnapshotKey].(string); ok && strings.TrimSpace(encrypted) != "" {
			key, err := model.DecryptMediaJobProviderCredential(encrypted)
			if err != nil {
				return "", fmt.Errorf("%w: decrypt stored provider credential: %v", errVideoProviderConfiguration, err)
			}
			return key, nil
		}
	}
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, nil
	}
	if snapshot != nil {
		if rawIndex, exists := snapshot["channel_multi_key_index"]; exists {
			index := -1
			switch value := rawIndex.(type) {
			case float64:
				index = int(value)
			case int:
				index = value
			}
			keys := channel.GetKeys()
			if index < 0 || index >= len(keys) {
				return "", fmt.Errorf("%w: stored channel key index is unavailable", errVideoProviderConfiguration)
			}
			return keys[index], nil
		}
	}
	return "", fmt.Errorf("%w: stored channel key index is missing", errVideoProviderConfiguration)
}
