package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/capture"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/middleware"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/relay"
	"github.com/lazu-ai/lazu/internal/relay/channel"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	relayconstant "github.com/lazu-ai/lazu/internal/relay/constant"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/setting/model_setting"
	"github.com/lazu-ai/lazu/internal/types"
)

var mediaSubmissions = struct {
	sync.Mutex
	closing bool
	slots   chan struct{}
	pending sync.WaitGroup
}{slots: make(chan struct{}, 4)}

func reserveSubmission() func() {
	mediaSubmissions.Lock()
	defer mediaSubmissions.Unlock()
	if mediaSubmissions.closing {
		return nil
	}
	select {
	case mediaSubmissions.slots <- struct{}{}:
		mediaSubmissions.pending.Add(1)
		return sync.OnceFunc(func() { <-mediaSubmissions.slots; mediaSubmissions.pending.Done() })
	default:
		return nil
	}
}

// DrainMediaSubmissions stops admission before the API closes the ledger.
// Unfinished durable intents are never resubmitted on restart.
func DrainMediaSubmissions(ctx context.Context) error {
	mediaSubmissions.Lock()
	mediaSubmissions.closing = true
	mediaSubmissions.Unlock()
	done := make(chan struct{})
	go func() { mediaSubmissions.pending.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func managedMediaRule(c *gin.Context, info *relaycommon.RelayInfo) (dto.MediaTaskRule, bool) {
	var endpoint string
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations:
		endpoint = "image"
	case relayconstant.RelayModeImagesEdits:
		endpoint = "edit"
	case relayconstant.RelayModeAudioSpeech:
		endpoint = "audio"
		if c.Request.URL.Path == "/v1/audio/music" {
			endpoint = "music"
		}
	default:
		return dto.MediaTaskRule{}, false
	}
	h := c.Request.Header
	explicit := len(h.Values("Idempotency-Key")) != 0 || len(mediaDeliveryOptions(h)) != 0
	// Streaming cannot be replayed as a completed file. A default rule must
	// not capture an existing stream, or silently ignore an explicit key.
	if mediaStream(info) {
		return dto.MediaTaskRule{}, explicit
	}
	for _, rule := range info.ChannelOtherSettings.MediaTasks {
		if rule.Endpoint == endpoint && rule.Model == info.OriginModelName {
			return rule, true
		}
	}
	return dto.MediaTaskRule{Endpoint: endpoint, Model: info.OriginModelName}, endpoint == "music" || explicit
}

func mediaStream(info *relaycommon.RelayInfo) bool {
	audio, ok := info.Request.(*dto.AudioRequest)
	return info.IsStream || (ok && audio.StreamFormat == "sse")
}

func submitManagedMedia(c *gin.Context, info *relaycommon.RelayInfo, rule dto.MediaTaskRule) {
	if mediaStream(info) {
		writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest, types.D{"field": "stream", "reason": "streaming cannot be combined with media task delivery"})
		return
	}
	pref, ok := mediaDeliveryPreference(c, false)
	if !ok {
		return
	}
	if _, err := service.EnsureUserFileStorageClient(); err != nil {
		writeControlPlaneReadError(c, types.ErrorCodeStorageNotConfigured)
		return
	}
	raw, err := common.GetRequestBody(c)
	if err != nil {
		writeControlPlaneAPIError(c, types.NewRequestBodyError(err))
		return
	}
	digest, err := mediaFingerprint(c.Request.Header.Get("Content-Type"), raw)
	if err != nil {
		writeControlPlaneAPIError(c, types.NewRequestBodyError(err))
		return
	}
	op := model.MediaOperation{
		Endpoint: rule.Endpoint, Fingerprint: digest, StatusPath: rule.StatusPath,
		LookupPath: rule.LookupPath, CancelPath: rule.CancelPath,
		DebitUSDPath: rule.DebitUSDPath, RefundUSDPath: rule.RefundUSDPath,
	}
	snapshot := map[string]any{"model": info.OriginModelName}
	var adaptor channel.BaseAdaptor
	var requestBody io.Reader
	var prepareErr *types.LazuError
	kind := model.MediaJobKindImage
	switch request := info.Request.(type) {
	case *dto.ImageRequest:
		if request.N > 16 {
			writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest, types.D{"field": "n", "reason": "at most 16 images per job"})
			return
		}
		op.RequestedCount = max(1, int(request.N))
		op.Format = request.ResponseFormat
		if dto.IsSeedream(info.OriginModelName) {
			if opt := request.SequentialImageGenerationOptions; opt != nil && (opt.MaxImages < 1 || opt.MaxImages > 16) {
				writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest, types.D{"field": "max_images", "reason": "invalid image count"})
				return
			}
			estimate := request.SeedreamReservation()
			op.RequestedCount, op.ReferenceImages, op.Layer = len(estimate.Outputs), estimate.InputImages, request.LayerDecomposition
		}
		snapshot["n"], snapshot["size"], snapshot["quality"] = op.RequestedCount, request.Size, request.Quality
		adaptor, requestBody, prepareErr = relay.PrepareImageRequest(c, info)
	case *dto.AudioRequest:
		kind = model.MediaJobKindAudio
		op.RequestedCount = 1
		op.InputTokens = info.PromptTokens
		op.Format = request.ResponseFormat
		snapshot["seconds"] = rule.MaxSeconds
		adaptor, requestBody, prepareErr = relay.PrepareAudioRequest(c, info)
	default:
		writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest)
		return
	}
	if prepareErr != nil {
		writeControlPlaneAPIError(c, prepareErr)
		return
	}
	if req := info.NestedImage; req != nil {
		if rule.ImageProfile == "" || rule.StatusPath == "" {
			writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest)
			return
		}
		op.ImageProtocol = model.MediaImageNested
		if rule.FixedImage() {
			op.ImageProtocol = model.MediaImageFixed
		}
		op.ReferenceImages = len(req.Images)
		if req.Mask != "" {
			op.ReferenceImages++
		}
		op.InputTokens = max(1, info.PromptTokens)
		snapshot["resolution_tier"] = req.Resolution
	}
	if kind == model.MediaJobKindImage && info.ApiType == constant.APITypeGemini {
		op.ImageProtocol = model.MediaImageImagen
		if model_setting.IsGeminiModelSupportImagine(info.UpstreamModelName) {
			op.ImageProtocol = model.MediaImageGemini
			op.InputTokens = service.PromptTokensForUsage(c, info)
		}
	}
	endpoint, err := adaptor.GetRequestURL(info)
	if err != nil {
		writeInternalControlPlaneError(c, err)
		return
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" {
		writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest)
		return
	}
	if discount, ok := model.ResolvePlanDiscount(info.PricePlanID, info.UsingGroup, info.OriginModelName); ok {
		op.Discount = &discount
	}
	op.BoundOrigin = parsed.Scheme + "://" + parsed.Host
	body, _ := common.Marshal(snapshot)
	snap := mediaJobSnapshotWithContext(body, c)
	if op.StatusPath != "" {
		if _, err := service.MediaTaskEndpoint(&op, "example", ""); err != nil {
			writeInternalControlPlaneError(c, err)
			return
		}
		snap, err = mediaJobSnapshotWithProviderCredential(snap, c)
		if err != nil {
			writeInternalControlPlaneError(c, err)
			return
		}
	}
	// Resolve and authorize every input before the slot is occupied. No raw
	// file, prompt, multipart body or API key goes to the job table.
	channelID := info.ChannelId
	input := model.CreateMediaJobInput{
		ProjectID: info.ProjectID, PayerUserID: info.BillingUserID(), ActorUserID: info.ActorID(), UserID: c.GetInt("id"), TokenID: info.TokenId,
		Source: mediaJobSourceForRequest(c), ModelName: info.OriginModelName, Kind: kind, ChannelID: &channelID,
		RequestID: c.GetString(common.RequestIdKey), SessionID: info.SessionID, AgentID: info.AgentID, DeferProcessing: true, RequestSnapshot: snap,
	}
	if err := input.SetOperation(c.GetHeader("Idempotency-Key"), op); err != nil {
		writeControlPlaneReadError(c, types.ErrorCodeInvalidRequest, types.D{"field": "Idempotency-Key", "reason": "use at most 128 visible ASCII characters"})
		return
	}
	identity, rates := mediaJobAdmissionFromContext(c)
	input.SetAdmission(identity, rates)
	var release func()
	input.TryStart = func() bool {
		release = reserveSubmission()
		return release != nil
	}
	handedOff := false
	defer func() {
		if !handedOff && release != nil {
			release()
		}
	}()
	job, err := model.CreateMediaJob(input)
	if err != nil {
		if errors.Is(err, model.ErrMediaSubmissionBusy) {
			c.Header("Retry-After", "2")
			writeControlPlaneReadError(c, types.ErrorCodeGatewayOverloaded)
		} else if errors.Is(err, model.ErrMediaOperationConflict) {
			writeControlPlaneReadError(c, types.ErrorCodeStateConflict)
		} else {
			writeControlPlaneAPIError(c, mediaJobAdmissionError(c, err))
		}
		return
	}
	if job.Reused {
		common.SetContextKey(c, constant.ContextKeySuppressRelayTelemetry, true)
		deliverSubmission(c, job, pref)
		return
	}
	now := time.Now().UTC()
	if _, err = model.ReserveMediaJobBillingBeforeSubmit(job, now); err != nil {
		_ = job.Fail("admission_failed", "The operation was not submitted.", now, false)
		model.ReleaseMediaJobSpendBudgetReservation(*job)
		writeControlPlaneAPIError(c, mediaJobAdmissionError(c, errors.Join(model.ErrMediaJobBillingAdmission, err)))
		return
	}
	op = *job.OperationInfo()
	op.BeginSubmission(now, info.UpstreamModelName, channelID, common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex))
	saved, err := model.UpdateMediaJobSubmission(job.ID, job.UserID, model.UpdateMediaJobSubmissionInput{Operation: &op, RequestSnapshot: job.RequestSnapshot, CostSnapshot: job.CostSnapshot, ChannelID: job.ChannelID, Now: now})
	if err != nil {
		if model.RefundMediaJobBillingReservationDurably(*job, now) == nil {
			_ = job.Fail("intent_unavailable", "The operation was not submitted.", now, false)
		}
		writeInternalControlPlaneError(c, err)
		return
	}
	job = saved
	common.SetContextKey(c, constant.ContextKeySuppressRelayTelemetry, true)
	// Only the submission snapshot belongs to the request. Never project
	// a wait timeout, a client disconnect or the initial 202 as settlement.
	if _, exists := c.Get("routing_decision_id"); exists {
		middleware.SetManualRoutingOutcome(c, http.StatusAccepted, "")
		if e := middleware.RecordManualRoutingOutcomeSync(c, job); e != nil {
			if model.RefundMediaJobBillingReservationDurably(*job, now) == nil {
				_ = job.Fail("intent_unavailable", "The operation was not submitted.", now, false)
			}
			writeInternalControlPlaneError(c, e)
			return
		}
	} else {
		model.RecordMediaJobPendingLog(*job, now)
	}
	model.MarkRequestLogTarget(c, job.RequestID)
	if op.StatusPath != "" {
		info.MediaSubmissionKey = job.PublicID
	}
	// Use a detached copy only after admission and the immutable submission
	// intent have committed. The worker can recover by GET, never another POST.
	if !pref.async && kind == model.MediaJobKindImage && op.Format != "url" {
		ctx, release := service.WithInlineDelivery(c.Request.Context())
		defer release()
		c.Request = c.Request.WithContext(ctx)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 10*time.Minute)
	child := c.Copy()
	child.Writer = &submissionWriter{ResponseWriter: child.Writer, header: make(http.Header)}
	child.Request = c.Request.Clone(ctx)
	child.Request.Body = io.NopCloser(bytes.NewReader(nil))
	child.Request.MultipartForm = nil
	child.Request.Header.Del("Authorization")
	child.Request.Header.Del("X-Api-Key")
	child.Request.Header.Del("Idempotency-Key")
	child.Request.Header.Del("Prefer")
	copyInfo := *info
	copyInfo.Execution = &relaycommon.Execution{}
	common.SetContextKey(child, constant.ContextKeyRelayInfo, &copyInfo)
	submission := *saved
	finishCapture := capture.From(ctx).Hold()
	handedOff = true
	common.SafeCtxGo(ctx, "media-submit", func() {
		defer release()
		defer finishCapture()
		defer func() {
			if recover() != nil {
				common.IncrementOperationalCounter("media.submission.interrupted")
				_ = submission.AwaitReceipt(time.Now(), "submission_unverified", time.Now().Add(5*time.Second))
			}
		}()
		defer cancel()
		executeMediaSubmission(child, &copyInfo, adaptor, requestBody, submission)
	})
	deliverSubmission(c, job, pref)
}

func executeMediaSubmission(c *gin.Context, info *relaycommon.RelayInfo, a channel.BaseAdaptor, body io.Reader, job model.MediaJob) {
	resp, err := a.DoRequest(c, info, body)
	if op := job.OperationInfo(); op != nil && info.LastDispatch() != nil {
		op.Dispatch = info.MediaEvidence(op.Endpoint)
		if e := job.OperationCheckpoint(op, "", false); e != nil {
			common.IncrementOperationalCounter("media.receipt.persist_failed")
			if errors.Is(e, model.ErrMediaJobLeaseLost) {
				if resp != nil && resp.Body != nil {
					_ = resp.Body.Close()
				}
				return
			}
		}
	}
	if err == nil && resp != nil {
		err = service.AcceptMediaResult(c.Request.Context(), &job, resp, true)
	} else if info.LastDispatch() == nil {
		err = service.ErrMediaGenerationFailed
	} else {
		err = service.ErrMediaReceiptUnknown
	}
	if err == nil || errors.Is(err, model.ErrMediaJobLeaseLost) {
		return
	}
	now := time.Now().UTC()
	if errors.Is(err, service.ErrMediaGenerationFailed) || errors.Is(err, service.ErrMediaArtifactInvalid) || errors.Is(err, service.ErrMediaCanceled) {
		code, message := "generation_failed", "No usable media was returned."
		if errors.Is(err, service.ErrMediaPromptBlocked) {
			code, message = string(types.ErrorCodePromptBlocked), "The model blocked the prompt."
		}
		if errors.Is(err, service.ErrMediaCanceled) {
			code, message = "generation_canceled", "The upstream confirmed cancellation."
		}
		if refundErr := model.RefundMediaJobBillingReservationDurably(job, now); refundErr == nil {
			if job.Fail(code, message, now, false) == nil {
				model.RecordMediaJobFailureLog(job.ID, now)
			}
			return
		}
	}
	if e := job.AwaitReceipt(now, "submission_unverified", now.Add(5*time.Second)); e != nil {
		common.IncrementOperationalCounter("media.receipt.persist_failed")
	}
}

// Gin detaches the connection in Copy. An adaptor may still prepare response
// headers. Keep them local and reject any unexpected attempt at delivery.
type submissionWriter struct {
	gin.ResponseWriter
	header http.Header
}

func (w *submissionWriter) Header() http.Header           { return w.header }
func (*submissionWriter) Write([]byte) (int, error)       { return 0, io.ErrClosedPipe }
func (*submissionWriter) WriteString(string) (int, error) { return 0, io.ErrClosedPipe }
func (*submissionWriter) WriteHeaderNow()                 {}
func (*submissionWriter) Flush()                          {}
