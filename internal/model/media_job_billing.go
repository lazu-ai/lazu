package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/ledger"
	"github.com/lazu-ai/lazu/internal/relay/channel/video"
	usagepkg "github.com/lazu-ai/lazu/internal/usage"
	"github.com/lazu-ai/lazu/pkg/billing"
	"github.com/oklog/ulid/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MediaRates pins only the price dimensions used by managed images and
// audio. Neither an edited price row nor a lane switch can turn a hold for
// missing outputs into a charge.
type MediaRates struct {
	Customer mediaRate  `json:"customer"`
	Provider *mediaRate `json:"provider,omitempty"`
	Lane     string     `json:"lane"`
}
type mediaRate struct {
	ImageInput  *billing.MicroUSD    `json:"image_input,omitempty"`
	ImageOutput *billing.MicroUSD    `json:"image_output,omitempty"`
	PerRequest  bool                 `json:"per_request,omitempty"`
	Version     int64                `json:"version"`
	Request     *billing.MicroUSD    `json:"request,omitempty"`
	Second      *billing.MicroUSD    `json:"second,omitempty"`
	Input       *billing.MicroUSD    `json:"input,omitempty"`
	Output      *billing.MicroUSD    `json:"output,omitempty"`
	Images      *billing.ImagePrices `json:"images,omitempty"`
}

func freezeMediaRate(sheet billing.PriceSheet) mediaRate {
	return mediaRate{ImageInput: sheet.ImageInputPerMtokMicrousd, ImageOutput: sheet.ImageOutputPerMtokMicrousd, Version: sheet.PricingVersion, Request: sheet.RequestMicrousd, Second: sheet.SecondMicrousd, Input: sheet.InputPerMtokMicrousd, Output: sheet.OutputPerMtokMicrousd, Images: sheet.Images}
}
func (rate mediaRate) quote(fact usagepkg.Fact) billing.QuoteResult {
	u := billingUsageFromMediaFact(fact)
	if rate.Images != nil && fact.ImageUsage != nil {
		u.RequestCount = 0
		u.Images = fact.ImageUsage
	}
	// A flat customer price buys one request even for n > 1. Older
	// reservations and itemized image tariffs retain their original units.
	if rate.PerRequest && u.RequestCount > 0 {
		u.RequestCount = 1
	}
	if rate.Request == nil {
		u.RequestCount = 0
	}
	if rate.Second == nil {
		u.Seconds = 0
	}
	if rate.Input == nil {
		u.InputTokens = 0
	}
	if rate.Output == nil {
		u.OutputTokens = 0
	}
	return billing.Quote(u, billing.PriceSheet{ImageInputPerMtokMicrousd: rate.ImageInput, ImageOutputPerMtokMicrousd: rate.ImageOutput, ModelName: fact.ModelName, PricingVersion: rate.Version, RequestMicrousd: rate.Request, SecondMicrousd: rate.Second, InputPerMtokMicrousd: rate.Input, OutputPerMtokMicrousd: rate.Output, Images: rate.Images}, nil)
}

type MediaJobBillingResult struct {
	UsageFact               usagepkg.Fact
	CustomerQuote           billing.QuoteResult
	ProviderQuote           billing.QuoteResult
	CostSnapshot            JSONValue
	ChannelGroup            string
	CustomerPriceConfigured bool
	CustomerCharge          billing.MicroUSD
	ProviderCost            billing.MicroUSD
	AlreadySettled          bool
	// RequoteCapped is set when the provider's report priced the job above
	// mediaJobRequoteMaxFactor times its hold; the hold was settled instead.
	RequoteCapped         bool
	RequoteQuotedMicrousd billing.MicroUSD
	// ReferenceUnpriced is set when the job held for reference video but the
	// provider reported neither a cost nor tokens, so it settled on the
	// output alone.
	ReferenceUnpriced bool
}

// mediaJobRequoteMaxFactor bounds how far a provider's report may move a
// settlement above its hold. A report beyond it (a cost in the wrong unit, a
// runaway token count) settles at the hold and the operator is told.
const mediaJobRequoteMaxFactor = 2

var ErrMediaJobPriceNotConfigured = errors.New("media job price not configured")
var ErrMediaJobDurationRequired = errors.New("media job duration required")
var ErrMediaJobBillingReservationUnverified = errors.New("media job billing reservation is not backed by a ledger entry")

const (
	mediaJobBillingReservationAmountKey = "_billing_reserved_quota_microusd"
	mediaJobBillingReservationIDKey     = "_billing_reservation_id"
	mediaJobBillingReservationRefType   = "media_job_reservation"
	mediaJobBillingRefundRefType        = "media_job_reservation_refund"
)

func SettleMediaJobBilling(job MediaJob, now time.Time) (MediaJobBillingResult, error) {
	now = normalizeMediaJobTime(now)
	if modernMediaBilling() {
		if job.LedgerInputJSON == "" {
			return MediaJobBillingResult{}, ErrMediaJobLedgerInputMissing
		}
		if GatewayLedger() == nil {
			return MediaJobBillingResult{}, ledger.ErrUnavailable
		}
		return settleRedisMediaJob(job, now)
	}
	source := mediaJobSource(job)
	reservedQuota := MediaJobBillingReservationAmount(job)
	var result MediaJobBillingResult
	var quoteErr error
	if reservedQuota > 0 {
		verified, verificationErr := mediaJobBillingReservationActive(job, reservedQuota)
		if verificationErr != nil {
			return mediaJobBillingResultFromReservation(job, reservedQuota), verificationErr
		}
		if !verified {
			return mediaJobBillingResultFromReservation(job, reservedQuota), ErrMediaJobBillingReservationUnverified
		}
		// The delta between this result and the hold settles below.
		reserved := mediaJobBillingResultFromReservation(job, reservedQuota)
		result = settlementMediaJobBilling(job, reserved, reservedQuota, reserved.CustomerQuote.PricingVersion, mediaJobBudgetOccurredAt(job, now))
	} else {
		result, quoteErr = quoteMediaJobBilling(job)
		result.applyMediaPurchase(job.OperationInfo())
	}
	result.CostSnapshot = buildMediaJobCostSnapshot(result)
	if quoteErr != nil {
		return result, quoteErr
	}
	if CoreDB() == nil {
		if !result.CustomerPriceConfigured {
			return result, fmt.Errorf("%w: model=%s group=%s", ErrMediaJobPriceNotConfigured, job.ModelName, result.ChannelGroup)
		}
		return result, nil
	}
	tokenID, tokenKey := mediaJobTokenContext(job)
	chargeInput := SpendBudgetChargeInput{
		ProjectID: job.ProjectID, PayerUserID: job.BillingUserID(), ActorUserID: job.ActorID(),
		UserID:        job.BillingUserID(),
		TokenID:       tokenID,
		SessionID:     job.SessionID,
		AgentID:       job.AgentID,
		RequestID:     mediaJobSpendBudgetRequestID(job),
		LongRunning:   true,
		DeltaMicrousd: result.CustomerCharge,
		OccurredAt:    mediaJobBudgetOccurredAt(job, now),
	}
	ledgerInput := AdjustRelayQuotaWithLedgerInput{
		AcceptedSettlement: true,
		UserID:             job.BillingUserID(),
		TokenID:            tokenID,
		TokenKey:           tokenKey,
		QuotaDelta:         result.CustomerCharge,
		RefType:            MediaJobRefType,
		RefID:              job.PublicID,
		PricingVersion:     result.CustomerQuote.PricingVersion,
		Metadata: map[string]any{
			"source":              source,
			"media_job_id":        job.PublicID,
			"kind":                job.Kind,
			"model":               job.ModelName,
			"session_id":          job.SessionID,
			"agent_id":            job.AgentID,
			"request_id":          job.RequestID,
			"usage_fact":          result.UsageFact,
			"line_items":          result.CustomerQuote.LineItems,
			"provider_line_items": result.ProviderQuote.LineItems,
			"provider_cost_usd":   result.UsageFact.ProviderCostUSD,
		},
	}
	if reservedQuota > 0 {
		ledgerInput.QuotaDelta -= reservedQuota
		ledgerInput.Metadata["reserved_quota_microusd"] = reservedQuota
	}
	metadata := cloneLedgerMetadata(ledgerInput.Metadata)
	metadata["quota_delta"] = ledgerInput.QuotaDelta
	userCacheSnapshot := captureUserQuotaCacheSnapshot(ledgerInput.UserID)
	tokenCacheSnapshot := captureTokenQuotaCacheSnapshot(ledgerInput.TokenKey)
	tokenCacheKey := ledgerInput.TokenKey
	charged := false
	alreadySettled := false
	settledNow := false

	err := CoreDB().Transaction(func(tx *gorm.DB) error {
		var locked MediaJob
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", job.ID).
			First(&locked).Error; err != nil {
			return err
		}
		if locked.Attempts != job.Attempts || (job.Attempts > 0 && locked.LockedAt != job.LockedAt) {
			return ErrMediaJobLeaseLost
		}
		if locked.BillingSettledAt > 0 {
			alreadySettled = true
			result.AlreadySettled = true
			return nil
		}
		ledgerExists, err := mediaJobLedgerExistsTx(tx, locked.PublicID)
		if err != nil {
			return err
		}
		if ledgerExists {
			alreadySettled = true
			result.AlreadySettled = true
			if err := markMediaJobBillingSettledTx(tx, locked.ID, result, now); err != nil {
				common.SysLog("failed to mark media job billing settled after existing ledger: " + err.Error())
			}
			if result.CustomerCharge > 0 {
				if err := recordSpendBudgetChargeTx(tx, chargeInput); err != nil {
					return err
				}
				if err := releaseSpendBudgetReservationTx(tx, chargeInput); err != nil {
					return err
				}
			}
			return nil
		}

		if !result.CustomerPriceConfigured {
			return fmt.Errorf("%w: model=%s group=%s", ErrMediaJobPriceNotConfigured, job.ModelName, result.ChannelGroup)
		}
		if result.CustomerCharge <= 0 && ledgerInput.QuotaDelta == 0 {
			if err := markMediaJobBillingSettledTx(tx, locked.ID, result, now); err != nil {
				return err
			}
			settledNow = true
			return nil
		}

		// A verified reservation admitted this job before provider execution.
		// Budget changes must not prevent accounting for that accepted work.
		if result.CustomerCharge > 0 && reservedQuota <= 0 {
			var blockErr error
			if err := checkSpendBudgetBeforeChargeTx(tx, chargeInput, &blockErr); err != nil {
				return err
			}
			if blockErr != nil {
				return blockErr
			}
		}

		if ledgerInput.QuotaDelta != 0 {
			kind := WalletLedgerKindSpend
			if ledgerInput.QuotaDelta < 0 {
				kind = WalletLedgerKindRefund
			}
			resolvedTokenCacheKey, err := adjustRelayQuotaWithLedgerTx(tx, ledgerInput, kind, metadata)
			if err != nil {
				return err
			}
			tokenCacheKey = resolvedTokenCacheKey
			charged = true
		}
		if err := markMediaJobBillingSettledTx(tx, locked.ID, result, now); err != nil {
			return err
		}
		if result.CustomerCharge > 0 {
			if err := recordSpendBudgetChargeTx(tx, chargeInput); err != nil {
				return err
			}
			if err := releaseSpendBudgetReservationTx(tx, chargeInput); err != nil {
				return err
			}
		}
		settledNow = true
		return nil
	})
	if err != nil {
		return result, err
	}
	if charged {
		updateRelayQuotaCachesAfterCommit(ledgerInput.UserID, tokenCacheKey, ledgerInput.QuotaDelta, userCacheSnapshot, tokenCacheSnapshot)
	}
	if settledNow {
		updateMediaJobUsageCounters(job, result)
	}
	if alreadySettled && result.CustomerCharge > 0 {
		if err := RecordSpendBudgetCharge(chargeInput); err != nil {
			return result, err
		}
	}
	if settledNow || alreadySettled {
		recordMediaJobConsumeLog(job, result, now)
		runMediaJobChargedHooks(job, result.CustomerCharge)
	}
	return result, nil
}

// Apply a verified purchase after selecting the customer's quote. A refund
// on the provider side changes only our cost and margin, never that quote.
func (r *MediaJobBillingResult) applyMediaPurchase(op *MediaOperation) {
	if op == nil || op.Dispatch == nil {
		return
	}
	d := op.Dispatch
	if d.CostState != "reported" || d.DebitUSD == nil || d.CostUSD == nil {
		return
	}
	cost := billing.USD(*d.CostUSD)
	net := cost.Dollars()
	margin := (r.CustomerCharge - cost).Dollars()
	r.ProviderCost = cost
	r.UsageFact.ProviderCostUSD = &net
	r.UsageFact.GrossMarginUSD = &margin
	r.UsageFact.MissingCostDimensions = nil
	r.ProviderQuote = billing.QuoteResult{
		SubtotalMicrousd: cost, TotalMicrousd: cost,
		LineItems: []billing.LineItem{{Dimension: "provider_net_cost", Quantity: 1, UnitMicrousd: cost, AmountMicrousd: cost}},
	}
}

func settlementMediaJobBilling(job MediaJob, reserved MediaJobBillingResult, hold billing.MicroUSD, holdVersion int64, admittedAt time.Time) MediaJobBillingResult {
	op := job.OperationInfo()
	result := mediaJobSettlementQuote(job, op, reserved, hold, holdVersion, admittedAt)
	result.applyMediaPurchase(op)
	return result
}

// mediaJobSettlementQuote decides what a held job settles at, on both
// ledgers. The hold is final unless the provider reported a billing
// dimension of its own (Ark tokens, an aggregator's cost, the delivered
// length). Then the job is re-quoted on the sheet as it stood at admission,
// and the fresh quote replaces the hold only when it prices every dimension,
// comes from the same price version as the hold, is not zero against a real
// hold, and stays within mediaJobRequoteMaxFactor of it.
func mediaJobSettlementQuote(job MediaJob, op *MediaOperation, reserved MediaJobBillingResult, hold billing.MicroUSD, holdVersion int64, admittedAt time.Time) MediaJobBillingResult {
	reported := MediaJobHasReportedFacts(job)
	if op != nil && job.Kind != MediaJobKindVideo && len(op.Files) > 0 {
		reported = true
	}
	estimate, _ := mediaJobSnapshotFacts(job, MediaJobProviderFactsEstimateSnapshotKey)
	// A hold for reference video is the longest input the model accepts; it
	// is never charged. The provider's cost or tokens price the real input;
	// without either, the job settles on its output alone.
	referenceHeld := estimate.ReferenceSeconds > 0
	if !reported && !referenceHeld {
		return reserved
	}
	fallback := reserved
	if referenceHeld {
		fallback = mediaJobResultWithoutReferenceHold(reserved, estimate)
	}
	quoted, err := quoteMediaJobBillingFor(job, admittedAt, true)
	switch {
	case err != nil || !quoted.CustomerPriceConfigured:
		return fallback
	case len(quoted.CustomerQuote.MissingPriceDimensions) > 0:
		return fallback
	case (holdVersion == 0 || quoted.CustomerQuote.PricingVersion != holdVersion) && job.Kind == MediaJobKindVideo:
		// The lane was repriced while the job ran; it pays what it was quoted.
		return fallback
	case hold > 0 && quoted.CustomerCharge <= 0 && job.Kind == MediaJobKindVideo:
		return fallback
	case hold > 0 && quoted.CustomerCharge > hold*mediaJobRequoteMaxFactor:
		common.SysError(fmt.Sprintf("media job settled at its hold: job=%s model=%s hold_microusd=%d reported_microusd=%d", job.PublicID, job.ModelName, hold, quoted.CustomerCharge))
		reserved.RequoteCapped = true
		reserved.RequoteQuotedMicrousd = quoted.CustomerCharge
		return reserved
	}
	if referenceHeld {
		facts, _ := mediaJobSnapshotFacts(job, MediaJobProviderFactsSnapshotKey)
		if !reported || (facts.ProviderCostUSD == nil && facts.OutputTokens <= 0) {
			common.SysError(fmt.Sprintf("media job reference video unpriced: job=%s model=%s settled on output only", job.PublicID, job.ModelName))
			quoted.ReferenceUnpriced = true
		}
	}
	if quoted.ChannelGroup == "" {
		quoted.ChannelGroup = reserved.ChannelGroup
	}
	return quoted
}

// mediaJobResultWithoutReferenceHold scales a hold that included reference
// video down to its output share, for a settlement that cannot re-quote.
func mediaJobResultWithoutReferenceHold(reserved MediaJobBillingResult, estimate dto.VideoFacts) MediaJobBillingResult {
	total := estimate.Seconds + estimate.ReferenceSeconds
	if estimate.Seconds <= 0 || total <= 0 {
		return reserved
	}
	charge := billing.MicroUSD(int64(reserved.CustomerCharge) * estimate.Seconds / total)
	out := reserved
	out.CustomerCharge = charge
	out.CustomerQuote.TotalMicrousd = charge
	usd := charge.Dollars()
	out.UsageFact.CustomerCostUSD = &usd
	out.ReferenceUnpriced = true
	return out
}

func ReserveMediaJobBillingBeforeSubmit(job *MediaJob, now time.Time) (MediaJobBillingResult, error) {
	if job == nil {
		return MediaJobBillingResult{}, errors.New("media job is required")
	}
	now = normalizeMediaJobTime(now)
	if op := job.OperationInfo(); op != nil && job.Kind != MediaJobKindVideo && op.Rates == nil {
		channelID, lane := mediaJobChannelContext(*job)
		price, ok := GetActiveModelSellPrice(job.ModelName, lane)
		if !ok || !mediaJobSellPriceSupportsJob(*job, price) {
			return MediaJobBillingResult{}, ErrMediaJobPriceNotConfigured
		}
		op.Rates = &MediaRates{Lane: lane, Customer: freezeMediaRate(price.ToBillingPriceSheetAt(now))}
		if job.Kind == MediaJobKindImage {
			if err := price.ValidateImagePricing(job.ModelName); err != nil {
				return MediaJobBillingResult{}, fmt.Errorf("%w: %w", ErrMediaJobPriceNotConfigured, err)
			}
			op.Rates.Customer.PerRequest = price.ImagePricing == nil && price.RequestUSD != nil
		}
		if job.Kind == MediaJobKindAudio && op.Rates.Customer.Second != nil && firstPositiveInt64Field(mediaJobRequestFields(*job), "seconds") <= 0 {
			return MediaJobBillingResult{}, ErrMediaJobDurationRequired
		}
		if cost, ok := GetActiveProviderCostPrice(job.ModelName, channelID); ok && mediaJobProviderCostSupportsJob(*job, cost) {
			frozen := freezeMediaRate(cost.ToBillingPriceSheet())
			op.Rates.Provider = &frozen
		}
		job.Operation = op.snapshot()
	}
	// Settlement re-quotes on the sheet as it stood at this admission.
	result, quoteErr := quoteMediaJobBillingAt(*job, now)
	result.CostSnapshot = buildMediaJobCostSnapshot(result)
	if quoteErr != nil {
		return result, quoteErr
	}
	if !result.CustomerPriceConfigured {
		return result, fmt.Errorf("%w: model=%s group=%s", ErrMediaJobPriceNotConfigured, job.ModelName, result.ChannelGroup)
	}
	if (job.Kind == MediaJobKindVideo || job.OperationInfo() != nil) && result.CustomerCharge <= 0 && len(result.CustomerQuote.MissingPriceDimensions) > 0 {
		// The lane prices nothing of this estimate (a provider-cost lane
		// without a per-second price, say), so the hold would be zero and the
		// clip free whenever the provider leaves its cost out. A lane that is
		// free on purpose has no missing dimension and still passes.
		return result, fmt.Errorf("%w: model=%s group=%s missing=%s", ErrMediaJobPriceNotConfigured, job.ModelName, result.ChannelGroup, strings.Join(result.CustomerQuote.MissingPriceDimensions, ","))
	}
	if modernMediaBilling() {
		return reserveRedisMediaJob(job, result, now)
	}
	if result.CustomerCharge <= 0 {
		if err := CheckProjectPaymentAdmission(job.ProjectID); err != nil {
			return result, err
		}
		job.CostSnapshot = result.CostSnapshot
		return result, nil
	}
	if CoreDB() == nil {
		job.CostSnapshot = result.CostSnapshot
		return result, nil
	}
	reservationID, err := setMediaJobBillingReservationWithID(job, result.CustomerCharge, common.GeneratePublicID("mres"), now)
	if err != nil {
		return result, err
	}
	tokenID, tokenKey := mediaJobTokenContext(*job)
	chargeInput := SpendBudgetChargeInput{
		ProjectID: job.ProjectID, PayerUserID: job.BillingUserID(), ActorUserID: job.ActorID(),
		UserID:        job.BillingUserID(),
		TokenID:       tokenID,
		SessionID:     job.SessionID,
		AgentID:       job.AgentID,
		RequestID:     mediaJobSpendBudgetRequestID(*job),
		LongRunning:   true,
		DeltaMicrousd: result.CustomerCharge,
		OccurredAt:    mediaJobBudgetOccurredAt(*job, now),
	}
	metadata := map[string]any{
		"source":       mediaJobSource(*job),
		"media_job":    job.PublicID,
		"model":        job.ModelName,
		"kind":         job.Kind,
		"request_id":   job.RequestID,
		"reservation":  reservationID,
		"quota_amount": result.CustomerCharge,
	}
	var tokenCacheKey string
	var blockErr error
	checkSpendBudget := spendBudgetTablesReady(CoreDB(), true, true, true)
	userCacheSnapshot := captureUserQuotaCacheSnapshot(job.BillingUserID())
	tokenCacheSnapshot := captureTokenQuotaCacheSnapshot(tokenKey)
	err = CoreDB().Transaction(func(tx *gorm.DB) error {
		if err := checkProjectPaymentHoldTx(tx, job.ProjectID); err != nil {
			return err
		}
		if checkSpendBudget {
			if err := checkSpendBudgetBeforeChargeTx(tx, chargeInput, &blockErr); err != nil {
				return err
			}
			if blockErr != nil {
				// Commit the blocked-attempt alert without reserving quota or
				// mutating the durable media job.
				return nil
			}
		}
		resolvedTokenCacheKey, err := adjustRelayQuotaWithLedgerTx(tx, AdjustRelayQuotaWithLedgerInput{
			UserID:         job.BillingUserID(),
			TokenID:        tokenID,
			TokenKey:       tokenKey,
			QuotaDelta:     result.CustomerCharge,
			RefType:        mediaJobBillingReservationRefType,
			RefID:          reservationID,
			PricingVersion: result.CustomerQuote.PricingVersion,
			Metadata:       metadata,
		}, WalletLedgerKindSpend, metadata)
		if err != nil {
			return err
		}
		tokenCacheKey = resolvedTokenCacheKey
		if job.ID > 0 {
			update := tx.Model(&MediaJob{}).
				Where("id = ? AND user_id = ? AND attempts = ? AND status IN ?", job.ID, job.UserID, job.Attempts, []string{MediaJobStatusPending, MediaJobStatusRunning}).
				Updates(map[string]any{
					"request_snapshot": job.RequestSnapshot,
					"cost_snapshot":    result.CostSnapshot,
				})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected == 0 {
				return ErrMediaJobAlreadyCompleted
			}
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if blockErr != nil {
		return result, blockErr
	}
	if tokenCacheKey == "" {
		tokenCacheKey = tokenKey
	}
	updateRelayQuotaCachesAfterCommit(job.BillingUserID(), tokenCacheKey, result.CustomerCharge, userCacheSnapshot, tokenCacheSnapshot)
	job.CostSnapshot = result.CostSnapshot
	return result, nil
}

func CarryMediaJobBillingReservation(target *MediaJob, source *MediaJob) error {
	if target == nil || source == nil {
		return errors.New("media job is required")
	}
	if target.admission == nil {
		target.admission = source.admission
	}
	target.LedgerInputJSON = source.LedgerInputJSON
	if target.ID > 0 && source.LedgerInputJSON != "" {
		if err := CoreDB().Model(&MediaJob{}).Where("id = ?", target.ID).Update("ledger_input_json", source.LedgerInputJSON).Error; err != nil {
			return err
		}
	}
	amount := MediaJobBillingReservationAmount(*source)
	reservationID := mediaJobBillingReservationID(*source)
	if amount > 0 {
		if reservationID == "" {
			return errors.New("media job billing reservation is missing")
		}
		if _, err := setMediaJobBillingReservationWithID(target, amount, reservationID, mediaJobBudgetOccurredAt(*source, source.CreatedAt)); err != nil {
			return err
		}
	}

	reserved := mediaJobBillingResultFromReservation(*source, amount)
	targetQuote, err := quoteMediaJobBilling(*target)
	if err != nil {
		return err
	}
	reserved.ProviderQuote = targetQuote.ProviderQuote
	reserved.ProviderCost = targetQuote.ProviderCost
	reserved.UsageFact.ChannelID = targetQuote.UsageFact.ChannelID
	reserved.UsageFact.ProviderFamily = targetQuote.UsageFact.ProviderFamily
	reserved.UsageFact.ProviderCostUSD = targetQuote.UsageFact.ProviderCostUSD
	reserved.UsageFact.GrossMarginUSD = nil
	if reserved.UsageFact.CustomerCostUSD != nil && reserved.UsageFact.ProviderCostUSD != nil {
		margin := *reserved.UsageFact.CustomerCostUSD - *reserved.UsageFact.ProviderCostUSD
		reserved.UsageFact.GrossMarginUSD = &margin
	}
	target.CostSnapshot = buildMediaJobCostSnapshot(reserved)
	return nil
}

func MediaJobBillingReservationAmount(job MediaJob) billing.MicroUSD {
	fields := mediaJobRequestFields(job)
	return billing.MicroUSD(firstPositiveInt64Field(fields, mediaJobBillingReservationAmountKey))
}

func RefundMediaJobBillingReservation(job MediaJob, now time.Time) error {
	if modernMediaBilling() {
		// A submission rejected before Reserve owns no financial hold.
		if job.LedgerInputJSON == "" {
			return nil
		}
		if GatewayLedger() == nil {
			return ledger.ErrUnavailable
		}
		return releaseRedisMediaJob(job)
	}
	recovered, err := recoverMediaJobBillingReservationFromLedger(job)
	if err != nil {
		return err
	}
	job = recovered
	defer ReleaseMediaJobSpendBudgetReservation(job)
	amount := MediaJobBillingReservationAmount(job)
	reservationID := mediaJobBillingReservationID(job)
	if amount <= 0 || reservationID == "" || CoreDB() == nil {
		return nil
	}
	verified, err := mediaJobBillingReservationVerified(job, amount)
	if err != nil {
		return err
	}
	if !verified {
		return ErrMediaJobBillingReservationUnverified
	}
	refundID := reservationID + ":refund"
	exists, err := mediaJobLedgerReferenceExists(mediaJobBillingRefundRefType, refundID, job.BillingUserID())
	if err != nil {
		return err
	}
	if !exists {
		tokenID, tokenKey := mediaJobTokenContext(job)
		if err := AdjustRelayQuotaWithLedger(AdjustRelayQuotaWithLedgerInput{
			AcceptedSettlement: true,
			UserID:             job.BillingUserID(),
			TokenID:            tokenID,
			TokenKey:           tokenKey,
			QuotaDelta:         -amount,
			RefType:            mediaJobBillingRefundRefType,
			RefID:              refundID,
			Metadata: map[string]any{
				"source":      mediaJobSource(job),
				"media_job":   job.PublicID,
				"model":       job.ModelName,
				"kind":        job.Kind,
				"request_id":  job.RequestID,
				"reservation": reservationID,
				"refunded_at": normalizeMediaJobTime(now).Unix(),
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

func RefundMediaJobBillingReservationDurably(job MediaJob, now time.Time) error {
	if modernMediaBilling() {
		return RefundMediaJobBillingReservation(job, now)
	}
	recovered, recoverErr := recoverMediaJobBillingReservationFromLedger(job)
	if recoverErr != nil {
		return recoverErr
	}
	job = recovered
	refundErr := RefundMediaJobBillingReservation(job, now)
	if refundErr == nil {
		return nil
	}
	if errors.Is(refundErr, ErrMediaJobBillingReservationUnverified) {
		return refundErr
	}
	amount := MediaJobBillingReservationAmount(job)
	reservationID := mediaJobBillingReservationID(job)
	if amount <= 0 || reservationID == "" || CoreDB() == nil {
		return refundErr
	}
	tokenID, tokenKey := mediaJobTokenContext(job)
	tokenUnlimited := false
	if tokenID > 0 {
		if token, err := GetTokenById(tokenID); err == nil && token != nil {
			tokenUnlimited = token.UnlimitedQuota
			if tokenKey == "" {
				tokenKey = token.Key
			}
		}
	}
	costFields := map[string]any{}
	_ = common.Unmarshal(job.CostSnapshot, &costFields)
	pricingVersion, _ := int64FromAny(costFields["pricing_version"])
	refundID := reservationID + ":refund"
	metadata := common.MapToJsonStr(map[string]any{
		"source":      mediaJobSource(job),
		"media_job":   job.PublicID,
		"model":       job.ModelName,
		"kind":        job.Kind,
		"request_id":  job.RequestID,
		"reservation": reservationID,
		"refund_id":   refundID,
	})
	recordErr := RecordSettlementFailure(SettlementFailure{
		ProjectID: job.ProjectID, ActorUserID: job.ActorID(),
		RequestID:      mediaJobSpendBudgetRequestID(job),
		UserID:         job.BillingUserID(),
		TokenID:        tokenID,
		TokenKey:       tokenKey,
		TokenUnlimited: tokenUnlimited,
		QuotaDelta:     -amount,
		PreConsumed:    amount,
		RefType:        mediaJobBillingRefundRefType,
		RefID:          refundID,
		PricingVersion: pricingVersion,
		Error:          refundErr.Error(),
		LastError:      refundErr.Error(),
		Status:         SettlementFailureStatusOpen,
		Metadata:       metadata,
	})
	if recordErr != nil {
		return fmt.Errorf("refund media job billing reservation: %v; persist retry: %w", refundErr, recordErr)
	}
	return refundErr
}

func CheckMediaJobBillingBeforeArtifactFetch(job MediaJob, now time.Time) error {
	if modernMediaBilling() {
		if GatewayLedger() == nil {
			return ledger.ErrUnavailable
		}
		input, err := mediaRedisInput(job)
		if err != nil {
			return err
		}
		return GatewayLedger().Extend(context.Background(), input.RequestID, time.Now().Add(45*time.Minute))
	}
	now = normalizeMediaJobTime(now)
	result, quoteErr := quoteMediaJobBilling(job)
	if quoteErr != nil {
		return quoteErr
	}
	if CoreDB() == nil {
		if !result.CustomerPriceConfigured {
			return fmt.Errorf("%w: model=%s group=%s", ErrMediaJobPriceNotConfigured, job.ModelName, result.ChannelGroup)
		}
		return nil
	}
	if !result.CustomerPriceConfigured {
		return fmt.Errorf("%w: model=%s group=%s", ErrMediaJobPriceNotConfigured, job.ModelName, result.ChannelGroup)
	}
	if result.CustomerCharge <= 0 {
		return nil
	}
	if err := checkMediaJobQuotaBeforeCharge(job, result.CustomerCharge); err != nil {
		return err
	}
	tokenID, _ := mediaJobTokenContext(job)
	return CheckSpendBudgetBeforeCharge(SpendBudgetChargeInput{
		ProjectID: job.ProjectID, PayerUserID: job.BillingUserID(), ActorUserID: job.ActorID(),
		UserID:        job.BillingUserID(),
		TokenID:       tokenID,
		SessionID:     job.SessionID,
		AgentID:       job.AgentID,
		RequestID:     mediaJobSpendBudgetRequestID(job),
		LongRunning:   true,
		DeltaMicrousd: result.CustomerCharge,
		OccurredAt:    mediaJobBudgetOccurredAt(job, now),
	})
}

func checkMediaJobQuotaBeforeCharge(job MediaJob, charge billing.MicroUSD) error {
	if charge <= 0 || CoreDB() == nil {
		return nil
	}
	var userCount int64
	if err := CoreDB().Model(&User{}).Where("id = ? AND quota >= ?", job.BillingUserID(), charge).Count(&userCount).Error; err != nil {
		return err
	}
	if userCount == 0 {
		return fmt.Errorf("user quota is not enough, need quota: %d", charge)
	}
	if job.TokenID == nil || *job.TokenID <= 0 {
		return nil
	}
	var token Token
	if err := CoreDB().Select("id", "remain_quota", "unlimited_quota").First(&token, *job.TokenID).Error; err != nil {
		return err
	}
	if !token.UnlimitedQuota && token.RemainQuota < charge {
		return fmt.Errorf("token quota is not enough, need quota: %d", charge)
	}
	return nil
}

func setMediaJobBillingReservationWithID(job *MediaJob, amount billing.MicroUSD, reservationID string, admittedAt ...time.Time) (string, error) {
	if job == nil || amount < 0 || strings.TrimSpace(reservationID) == "" {
		return "", errors.New("invalid media job billing reservation")
	}
	fields := map[string]any{}
	if len(job.RequestSnapshot) > 0 {
		if err := common.Unmarshal(job.RequestSnapshot, &fields); err != nil {
			return "", err
		}
	}
	if len(admittedAt) > 0 && !admittedAt[0].IsZero() {
		// Always overwrite request-supplied values with the trusted admission.
		fields["_billing_budget_occurred_at"] = admittedAt[0].UTC().Format(time.RFC3339Nano)
	}
	fields[mediaJobBillingReservationAmountKey] = amount
	fields[mediaJobBillingReservationIDKey] = strings.TrimSpace(reservationID)
	body, err := common.Marshal(fields)
	if err != nil {
		return "", err
	}
	job.RequestSnapshot = JSONValue(body)
	return strings.TrimSpace(reservationID), nil
}

// Reservation admission time survives process retries and media job handoff.
func mediaJobBudgetOccurredAt(job MediaJob, fallback time.Time) time.Time {
	if MediaJobBillingReservationAmount(job) <= 0 {
		return fallback
	}
	raw := firstStringField(mediaJobRequestFields(job), "_billing_budget_occurred_at")
	if at, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return at.UTC()
	}
	return fallback
}

func mediaJobBillingReservationID(job MediaJob) string {
	return firstStringField(mediaJobRequestFields(job), mediaJobBillingReservationIDKey)
}

func mediaJobLedgerReferenceExists(refType string, refID string, userID int) (bool, error) {
	if CoreDB() == nil || strings.TrimSpace(refType) == "" || strings.TrimSpace(refID) == "" {
		return false, nil
	}
	var count int64
	err := CoreDB().Model(&WalletLedger{}).
		Where("user_id = ? AND ref_type = ? AND ref_id = ?", userID, refType, refID).
		Count(&count).Error
	return count > 0, err
}

func mediaJobBillingReservationVerified(job MediaJob, amount billing.MicroUSD) (bool, error) {
	if CoreDB() == nil || amount <= 0 {
		return false, nil
	}
	reservationID := mediaJobBillingReservationID(job)
	if reservationID == "" {
		return false, nil
	}
	var ledger WalletLedger
	result := CoreDB().Model(&WalletLedger{}).
		Select("delta_microusd").
		Where(
			"user_id = ? AND ref_type = ? AND ref_id = ?",
			job.BillingUserID(),
			mediaJobBillingReservationRefType,
			reservationID,
		).
		First(&ledger)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if result.Error != nil {
		return false, result.Error
	}
	return ledger.DeltaMicrousd == -amount, nil
}

func mediaJobBillingReservationActive(job MediaJob, amount billing.MicroUSD) (bool, error) {
	verified, err := mediaJobBillingReservationVerified(job, amount)
	if err != nil || !verified {
		return verified, err
	}
	reservationID := mediaJobBillingReservationID(job)
	if reservationID == "" {
		return false, nil
	}
	refunded, err := mediaJobLedgerReferenceExists(
		mediaJobBillingRefundRefType,
		reservationID+":refund",
		job.BillingUserID(),
	)
	if err != nil {
		return false, err
	}
	return !refunded, nil
}

func recoverMediaJobBillingReservationFromLedger(job MediaJob) (MediaJob, error) {
	if CoreDB() == nil || job.ID == 0 || job.BillingUserID() <= 0 || strings.TrimSpace(job.PublicID) == "" ||
		MediaJobBillingReservationAmount(job) > 0 {
		return job, nil
	}
	var ledgers []WalletLedger
	err := CoreDB().Model(&WalletLedger{}).
		Select("ref_id", "delta_microusd", "metadata").
		Where(
			"user_id = ? AND ref_type = ? AND metadata LIKE ?",
			job.BillingUserID(),
			mediaJobBillingReservationRefType,
			"%\"media_job\":\""+strings.ReplaceAll(job.PublicID, `"`, `\"`)+"\"%",
		).
		Order("id DESC").
		Find(&ledgers).Error
	if err != nil {
		return job, err
	}
	for _, ledger := range ledgers {
		var fields map[string]any
		if err := json.Unmarshal([]byte(ledger.Metadata), &fields); err != nil {
			continue
		}
		if firstStringField(fields, "media_job") != job.PublicID {
			continue
		}
		amount := billing.MicroUSD(firstPositiveInt64Field(fields, "quota_amount"))
		if amount <= 0 && ledger.DeltaMicrousd < 0 {
			amount = -ledger.DeltaMicrousd
		}
		reservationID := firstStringField(fields, "reservation")
		if reservationID == "" {
			reservationID = ledger.RefID
		}
		if amount <= 0 || strings.TrimSpace(reservationID) == "" {
			continue
		}
		if _, err := setMediaJobBillingReservationWithID(&job, amount, reservationID); err != nil {
			return job, err
		}
		update := CoreDB().Model(&MediaJob{}).
			Where("id = ? AND user_id = ? AND status IN ?", job.ID, job.UserID, []string{MediaJobStatusPending, MediaJobStatusRunning}).
			Update("request_snapshot", job.RequestSnapshot)
		if update.Error != nil {
			return job, update.Error
		}
		return job, nil
	}
	return job, nil
}

func updateMediaJobUsageCounters(job MediaJob, result MediaJobBillingResult) {
	if job.BillingUserID() > 0 {
		UpdateUserUsedQuota(job.BillingUserID(), result.CustomerCharge)
	}
}

func mediaJobLedgerExistsTx(tx *gorm.DB, publicID string) (bool, error) {
	if tx == nil || publicID == "" {
		return false, nil
	}
	var count int64
	if err := tx.Model(&WalletLedger{}).
		Where("ref_type = ? AND ref_id = ?", MediaJobRefType, publicID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func markMediaJobBillingSettledTx(tx *gorm.DB, jobID uint, result MediaJobBillingResult, now time.Time) error {
	if tx == nil || jobID == 0 {
		return nil
	}
	return tx.Model(&MediaJob{}).
		Where("id = ?", jobID).
		Updates(map[string]any{
			"billing_settled_at": now.Unix(),
			"cost_snapshot":      jsonValueOrDefault(result.CostSnapshot, "{}"),
		}).Error
}

func quoteMediaJobBilling(job MediaJob) (MediaJobBillingResult, error) {
	return quoteMediaJobBillingAt(job, time.Now())
}

// quoteMediaJobBillingAt prices the job on the sell price sheet as it stood
// at `at` (peak-hour adjustments are time-of-day dependent).
func quoteMediaJobBillingAt(job MediaJob, at time.Time) (MediaJobBillingResult, error) {
	return quoteMediaJobBillingFor(job, at, false)
}

// quoteMediaJobBillingFor prices for a hold, or for settlement, which drops
// the reference-video hold (see mediaJobMediaUnitsFor).
func quoteMediaJobBillingFor(job MediaJob, at time.Time, settle bool) (MediaJobBillingResult, error) {
	channelID, channelGroup := mediaJobChannelContext(job)
	usageFact := mediaJobUsageFactFor(job, channelID, settle)
	result := MediaJobBillingResult{
		UsageFact:    usageFact,
		ChannelGroup: channelGroup,
	}
	customerQuote := billing.QuoteResult{}
	customerPriceConfigured := false
	providerQuote := billing.QuoteResult{}
	if op := job.OperationInfo(); op != nil && op.Rates != nil && job.Kind != MediaJobKindVideo {
		result.ChannelGroup = op.Rates.Lane
		customerPriceConfigured = true
		customerQuote = op.Rates.Customer.quote(usageFact)
		if plan := op.Discount; plan != nil {
			customerQuote = billing.ApplyPlanDiscount(customerQuote, nil, plan.Pct, billing.PlanDiscountApplied{
				ID: plan.PlanID, Name: plan.PlanName, Rule: plan.Rule, Subject: plan.Subject,
			})
		}
		if op.Rates.Provider != nil {
			providerQuote = op.Rates.Provider.quote(usageFact)
		}
	} else {
		if sellPrice, ok := GetActiveModelSellPrice(job.ModelName, channelGroup); ok && mediaJobSellPriceSupportsJob(job, sellPrice) {
			customerPriceConfigured = true
			customerFact, err := mediaJobFactForPrice(job, usageFact, videoPriceModesOfSellPrice(sellPrice), true)
			if err != nil {
				result.CustomerPriceConfigured = true
				return result, err
			}
			usageFact = customerFact
			customerQuote = billing.Quote(billingUsageFromMediaFact(customerFact), sellPrice.ToBillingPriceSheetAt(at), nil)
		}
		if channelID > 0 {
			if providerPrice, ok := GetActiveProviderCostPrice(job.ModelName, channelID); ok && mediaJobProviderCostSupportsJob(job, providerPrice) {
				providerFact, err := mediaJobFactForPrice(job, result.UsageFact, videoPriceModesOfProviderPrice(providerPrice), false)
				if err != nil {
					return result, err
				}
				providerQuote = billing.Quote(billingUsageFromMediaFact(providerFact), providerPrice.ToBillingPriceSheet(), nil)
			}
		}
	}
	customerCharge := customerQuote.TotalMicrousd
	providerCost := providerQuote.TotalMicrousd
	if customerCharge > 0 {
		value := customerCharge.Dollars()
		usageFact.CustomerCostUSD = &value
	}
	if providerCost > 0 {
		value := providerCost.Dollars()
		usageFact.ProviderCostUSD = &value
	}
	if usageFact.CustomerCostUSD != nil && usageFact.ProviderCostUSD != nil {
		value := *usageFact.CustomerCostUSD - *usageFact.ProviderCostUSD
		usageFact.GrossMarginUSD = &value
	}
	usageFact = usageFact.Normalize()
	result.UsageFact = usageFact
	result.CustomerQuote = customerQuote
	result.ProviderQuote = providerQuote
	result.CustomerPriceConfigured = customerPriceConfigured
	result.CustomerCharge = customerCharge
	result.ProviderCost = providerCost
	return result, nil
}

// videoPriceModes says which video dimensions a price row can turn into money.
type videoPriceModes struct {
	seconds bool
	tokens  bool
	cost    bool
	request bool
}

func (m videoPriceModes) any() bool { return m.seconds || m.tokens || m.cost || m.request }

func videoPriceModesOfSellPrice(price ModelSellPrice) videoPriceModes {
	video := price.VideoPricing
	return videoPriceModes{
		seconds: price.SecondUSD != nil || (video != nil && (video.SecondUSD != nil || len(video.ResolutionSecondUSD) > 0)),
		tokens:  price.OutputPerMtok != nil,
		cost:    video.FollowsProviderCost(),
		request: price.RequestUSD != nil,
	}
}

func videoPriceModesOfProviderPrice(price ProviderCostPrice) videoPriceModes {
	video := price.VideoPricing
	return videoPriceModes{
		seconds: price.SecondUSD != nil || (video != nil && (video.SecondUSD != nil || len(video.ResolutionSecondUSD) > 0)),
		tokens:  price.OutputPerMtok != nil,
		cost:    video.FollowsProviderCost(),
		request: price.RequestUSD != nil,
	}
}

// ValidateImagePricing keeps the same admission checks for immediate and
// deferred images. A flat price cannot represent a missing layer tariff.
func (price ModelSellPrice) ValidateImagePricing(name string) error {
	if !dto.IsSeedream(name) {
		return nil
	}
	p := price.ImagePricing
	if p == nil {
		return errors.New("Seedream image pricing is not configured")
	}
	if strings.HasPrefix(dto.SeedreamName(name), "seedream-5-0-pro") && (p.PixelThreshold != 2610000 || p.HighResolutionOutputUSD == nil || p.LayerUSD == nil || p.HighResolutionLayerUSD == nil || p.ReferenceUSD == nil) {
		return errors.New("Seedream Pro pricing requires pixel, layer and reference prices")
	}
	return nil
}

func mediaJobSellPriceSupportsJob(job MediaJob, price ModelSellPrice) bool {
	if op := job.OperationInfo(); job.Kind == MediaJobKindImage && op != nil {
		switch op.ImageProtocol {
		case MediaImageNested:
			return price.ImageOutputPerMtok != nil && *price.ImageOutputPerMtok > 0 && price.ImageInputPerMtok != nil && price.InputPerMtok != nil && price.OutputPerMtok != nil && price.RequestUSD == nil && price.ImagePricing == nil
		case MediaImageFixed:
			return price.RequestUSD != nil && *price.RequestUSD > 0 && price.ImagePricing == nil && op.RequestedCount == 1
		}
	}
	switch job.Kind {
	case MediaJobKindVideo:
		return videoPriceModesOfSellPrice(price).any()
	case MediaJobKindImage:
		return price.RequestUSD != nil || price.ImagePricing != nil
	case MediaJobKindAudio:
		return price.RequestUSD != nil || price.SecondUSD != nil || price.InputPerMtok != nil
	default:
		return price.SecondUSD != nil || price.RequestUSD != nil
	}
}

func mediaJobProviderCostSupportsJob(job MediaJob, price ProviderCostPrice) bool {
	switch job.Kind {
	case MediaJobKindVideo:
		return videoPriceModesOfProviderPrice(price).any()
	case MediaJobKindImage:
		return price.RequestUSD != nil || price.ImagePricing != nil
	case MediaJobKindAudio:
		return price.RequestUSD != nil || price.SecondUSD != nil || price.InputPerMtok != nil
	default:
		return price.SecondUSD != nil || price.RequestUSD != nil
	}
}

// mediaJobFactForPrice checks that the fact carries a dimension the price
// row can bill: a reported cost, a token count or a duration, in that order
// of preference (the same order videoLines prices them). A row that only
// prices requests gets a request dimension.
func mediaJobFactForPrice(job MediaJob, fact usagepkg.Fact, modes videoPriceModes, requireDuration bool) (usagepkg.Fact, error) {
	fact = fact.Normalize()
	if job.Kind != MediaJobKindVideo {
		return fact, nil
	}
	units := fact.MediaUnits
	if units == nil {
		units = &usagepkg.MediaUnits{}
	}
	switch {
	case modes.cost && units.ReportedCostUSD != nil && *units.ReportedCostUSD > 0:
		return fact, nil
	case modes.tokens && units.OutputTokens > 0:
		return fact, nil
	case modes.seconds:
		if units.VideoSeconds <= 0 {
			if !requireDuration {
				return fact, nil
			}
			return fact, fmt.Errorf("%w: model=%s", ErrMediaJobDurationRequired, job.ModelName)
		}
		return fact, nil
	case modes.tokens || modes.cost:
		// Priced on a provider figure that has not arrived yet (the estimate
		// carries tokens for Ark; an aggregator's cost comes with the result).
		if !requireDuration {
			return fact, nil
		}
		if units.OutputTokens > 0 || units.VideoSeconds > 0 {
			return fact, nil
		}
		return fact, fmt.Errorf("%w: model=%s", ErrMediaJobDurationRequired, job.ModelName)
	}
	fact.Dimensions = ensureMediaJobDimensionAtLeast(fact.Dimensions, usagepkg.DimensionRequest, 1, usagepkg.UnitRequest)
	return fact.Normalize(), nil
}

func ensureMediaJobDimensionAtLeast(dimensions []usagepkg.DimensionUsage, name string, quantity int64, unit string) []usagepkg.DimensionUsage {
	if name == "" || quantity <= 0 {
		return dimensions
	}
	for idx := range dimensions {
		if dimensions[idx].Name == name {
			if dimensions[idx].Quantity < quantity {
				dimensions[idx].Quantity = quantity
			}
			if dimensions[idx].Unit == "" {
				dimensions[idx].Unit = unit
			}
			return dimensions
		}
	}
	return append(dimensions, usagepkg.DimensionUsage{Name: name, Quantity: quantity, Unit: unit})
}

func mediaJobUsageFact(job MediaJob, channelID int) usagepkg.Fact {
	return mediaJobUsageFactFor(job, channelID, false)
}

func mediaJobUsageFactFor(job MediaJob, channelID int, settle bool) usagepkg.Fact {
	units := mediaJobMediaUnitsFor(job, settle)
	tokenID := 0
	if job.TokenID != nil {
		tokenID = *job.TokenID
	}
	fact := usagepkg.Fact{
		Version:        usagepkg.FactVersion,
		RequestID:      job.RequestID,
		SessionID:      job.SessionID,
		AgentID:        job.AgentID,
		Source:         mediaJobSource(job),
		UserID:         job.ActorID(),
		TokenID:        tokenID,
		ChannelID:      channelID,
		ModelName:      job.ModelName,
		ProviderFamily: strings.ToLower(strings.TrimSpace(job.Provider)),
		MediaUnits:     &units,
	}
	if op := job.OperationInfo(); job.Kind == MediaJobKindImage && op != nil && op.ImageProtocol == MediaImageNested {
		u := op.ImageUsage
		if !settle || u == nil {
			per := 1120
			switch units.ResolutionTier {
			case "0.5K":
				per = 747
			case "2K":
				per = 1680
			case "4K":
				per = 2520
			}
			images := per * max(1, op.RequestedCount)
			u = &dto.Usage{PromptTokens: op.InputTokens*max(1, op.RequestedCount) + 2240*op.ReferenceImages*max(1, op.RequestedCount), CompletionTokens: images + 2048}
			u.PromptTokensDetails.ImageTokens = 2240 * op.ReferenceImages * max(1, op.RequestedCount)
			u.CompletionTokenDetails.ImageTokens = images
		}
		summary := usagepkg.SummaryFromDTO(u)
		fact.PromptTokens, fact.CompletionTokens = summary.PromptTokens, summary.CompletionTokens
		fact.InputTokens, fact.OutputTokens = summary.InputTokens, summary.OutputTokens
		fact.Dimensions = summary.Dimensions
	}
	if op := job.OperationInfo(); job.Kind == MediaJobKindImage && op != nil && op.Rates != nil && (op.Rates.Customer.Images != nil || (op.Rates.Provider != nil && op.Rates.Provider.Images != nil)) {
		fact.ImageUsage = &billing.ImageUsage{InputImages: op.ReferenceImages}
		for i := 0; i < int(units.ImageCount) && i < 17; i++ {
			pixels := int64(16777216)
			if settle && i < len(op.Files) {
				pixels = int64(op.Files[i].Width) * int64(op.Files[i].Height)
			}
			fact.ImageUsage.Outputs = append(fact.ImageUsage.Outputs, billing.ImageOutput{Pixels: pixels, Layer: op.Layer})
		}
	}
	if job.Kind == MediaJobKindAudio {
		if op := job.OperationInfo(); op != nil {
			fact.PromptTokens, fact.CompletionTokens = op.InputTokens, op.OutputTokens
			fact.TotalTokens = op.InputTokens + op.OutputTokens
			seconds := firstPositiveInt64Field(mediaJobRequestFields(job), "seconds")
			if settle && op.Seconds > 0 {
				seconds = op.Seconds
			}
			if seconds > 0 {
				fact.Dimensions = append(fact.Dimensions, usagepkg.DimensionUsage{Name: usagepkg.DimensionSecond, Quantity: seconds, Unit: usagepkg.UnitSecond})
			}
		}
		fact.Dimensions = append(fact.Dimensions, usagepkg.DimensionUsage{Name: usagepkg.DimensionRequest, Quantity: 1, Unit: usagepkg.UnitRequest})
	}
	if job.Kind == MediaJobKindVideo && units.VideoSeconds <= 0 {
		fact.Dimensions = append(fact.Dimensions, usagepkg.DimensionUsage{Name: usagepkg.DimensionRequest, Quantity: 1, Unit: usagepkg.UnitRequest})
	}
	return fact.Normalize()
}

// mediaJobMediaUnitsFor reads the dimensions to price. A hold includes the
// reference video the submission estimated; settlement never charges that
// estimate, and an Ark token estimate that counted it falls back to the
// output's own tokens when the provider reported none.
func mediaJobMediaUnitsFor(job MediaJob, settle bool) usagepkg.MediaUnits {
	fields := mediaJobRequestFields(job)
	units := usagepkg.MediaUnits{
		ResolutionTier: firstStringField(fields, "resolution_tier", "quality", "resolution", "size", "aspect_ratio", "aspectRatio"),
		ProviderUnit:   job.Kind,
	}
	switch job.Kind {
	case MediaJobKindImage:
		units.ImageCount = firstPositiveInt64Field(fields, "image_count", "imageCount", "n", "sample_count", "sampleCount")
		if op := job.OperationInfo(); settle && op != nil && len(op.Files) > 0 {
			units.ImageCount = int64(len(op.Files))
		}
		if units.ImageCount <= 0 {
			units.ImageCount = 1
		}
	case MediaJobKindVideo:
		units.VideoSeconds = firstPositiveInt64Field(fields, "video_seconds", "videoSeconds", "seconds", "duration_seconds", "durationSeconds", "duration")
		if facts, ok := MediaJobProviderFacts(job); ok {
			if facts.Seconds > 0 {
				units.VideoSeconds = facts.Seconds
			}
			if facts.Resolution != "" {
				units.ResolutionTier = facts.Resolution
			}
			units.OutputTokens = facts.OutputTokens
			units.ReportedCostUSD = facts.ProviderCostUSD
			units.FPS = facts.FPS
			units.Audio = facts.Audio
			units.Reported = facts.Reported
			if !settle {
				units.ReferenceSeconds = facts.ReferenceSeconds
			} else if facts.ReferenceSeconds > 0 {
				if reported, _ := mediaJobSnapshotFacts(job, MediaJobProviderFactsSnapshotKey); reported.OutputTokens <= 0 && units.OutputTokens > 0 {
					units.OutputTokens = video.ArkVideoTokens(facts.Resolution, facts.Ratio, facts.FPS, facts.Seconds)
				}
			}
		}
	}
	return units
}

func mediaJobRequestFields(job MediaJob) map[string]any {
	if len(job.RequestSnapshot) == 0 {
		return nil
	}
	var fields map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(job.RequestSnapshot)))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return nil
	}
	promoteNestedMediaRequestFields(fields)
	return fields
}

func promoteNestedMediaRequestFields(fields map[string]any) {
	if len(fields) == 0 {
		return
	}
	nested, ok := fields["parameters"].(map[string]any)
	if !ok || len(nested) == 0 {
		return
	}
	for key, value := range nested {
		if _, exists := fields[key]; exists {
			continue
		}
		fields[key] = value
	}
}

func mediaJobChannelContext(job MediaJob) (int, string) {
	if job.ChannelID == nil || *job.ChannelID <= 0 {
		return 0, ChannelLaneStable
	}
	selectedLane := mediaJobSelectedChannelLane(job)
	channel, err := GetChannelById(*job.ChannelID, true)
	if err != nil || channel == nil {
		if selectedLane != "" {
			return *job.ChannelID, selectedLane
		}
		return *job.ChannelID, ChannelLaneStable
	}
	if selectedLane != "" {
		return channel.Id, selectedLane
	}
	return channel.Id, firstMediaJobChannelLane(channel)
}

func mediaJobSelectedChannelLane(job MediaJob) string {
	fields := mediaJobRequestFields(job)
	return normalizeMediaJobSnapshotLane(firstStringField(fields, "final_group", "channel_group", "using_group"))
}

func normalizeMediaJobSnapshotLane(raw string) string {
	for _, candidate := range strings.Split(raw, ",") {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "" || candidate == "default" || candidate == "auto" {
			continue
		}
		lane := NormalizeChannelLane(candidate)
		if IsKnownChannelLane(lane) {
			return lane
		}
	}
	return ""
}

func firstMediaJobChannelLane(channel *Channel) string {
	if channel == nil {
		return ChannelLaneStable
	}
	for _, group := range channel.GetGroups() {
		lane := NormalizeChannelLane(group)
		if IsKnownChannelLane(lane) {
			return lane
		}
	}
	return ChannelLaneStable
}

func mediaJobTokenContext(job MediaJob) (int, string) {
	if job.TokenID == nil || *job.TokenID <= 0 {
		return 0, ""
	}
	token, err := GetTokenById(*job.TokenID)
	if err != nil || token == nil {
		return *job.TokenID, ""
	}
	return token.Id, token.Key
}

func mediaJobSpendBudgetRequestID(job MediaJob) string {
	if strings.TrimSpace(job.RequestID) != "" {
		return strings.TrimSpace(job.RequestID)
	}
	return strings.TrimSpace(job.PublicID)
}

func buildMediaJobCostSnapshot(result MediaJobBillingResult) JSONValue {
	body, err := common.Marshal(map[string]any{
		"source":                   result.UsageFact.Source,
		"pricing_version":          result.CustomerQuote.PricingVersion,
		"channel_group":            result.ChannelGroup,
		"usage_fact":               result.UsageFact,
		"customer_charge_microusd": result.CustomerCharge,
		"provider_cost_microusd":   result.ProviderCost,
		"customer_charge_usd":      result.UsageFact.CustomerCostUSD,
		"provider_cost_usd":        result.UsageFact.ProviderCostUSD,
		"gross_margin_usd":         result.UsageFact.GrossMarginUSD,
		"line_items":               result.CustomerQuote.LineItems,
		"provider_line_items":      result.ProviderQuote.LineItems,
	})
	if err != nil {
		return JSONValue([]byte("{}"))
	}
	return JSONValue(body)
}

func rewriteMediaJobCostSnapshotSource(snapshot JSONValue, source string) (JSONValue, error) {
	fields := map[string]any{}
	if len(strings.TrimSpace(string(snapshot))) > 0 {
		if err := common.Unmarshal(snapshot, &fields); err != nil {
			return nil, err
		}
	}
	fields["source"] = source
	if usageFact, ok := fields["usage_fact"].(map[string]any); ok {
		usageFact["source"] = source
	}
	body, err := common.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return JSONValue(body), nil
}

func mediaJobBillingResultFromReservation(job MediaJob, reservedQuota billing.MicroUSD) MediaJobBillingResult {
	type reservationSnapshot struct {
		ChannelGroup           string             `json:"channel_group"`
		PricingVersion         int64              `json:"pricing_version"`
		UsageFact              usagepkg.Fact      `json:"usage_fact"`
		CustomerChargeMicrousd billing.MicroUSD   `json:"customer_charge_microusd"`
		ProviderCostMicrousd   billing.MicroUSD   `json:"provider_cost_microusd"`
		CustomerChargeUSD      *float64           `json:"customer_charge_usd"`
		ProviderCostUSD        *float64           `json:"provider_cost_usd"`
		LineItems              []billing.LineItem `json:"line_items"`
		ProviderLineItems      []billing.LineItem `json:"provider_line_items"`
	}
	snapshot := reservationSnapshot{}
	_ = common.Unmarshal(job.CostSnapshot, &snapshot)

	usageFact := snapshot.UsageFact
	if usageFact.Version == 0 {
		channelID, _ := mediaJobChannelContext(job)
		usageFact = mediaJobUsageFact(job, channelID)
	}
	customerCharge := reservedQuota
	providerCost := snapshot.ProviderCostMicrousd
	if providerCost <= 0 && snapshot.ProviderCostUSD != nil {
		providerCost = billing.USD(*snapshot.ProviderCostUSD)
	}
	customerUSD := customerCharge.Dollars()
	usageFact.CustomerCostUSD = &customerUSD
	if providerCost > 0 {
		providerUSD := providerCost.Dollars()
		usageFact.ProviderCostUSD = &providerUSD
		grossMarginUSD := customerUSD - providerUSD
		usageFact.GrossMarginUSD = &grossMarginUSD
	}
	channelGroup := normalizeMediaJobSnapshotLane(snapshot.ChannelGroup)
	if channelGroup == "" {
		_, channelGroup = mediaJobChannelContext(job)
	}
	return MediaJobBillingResult{
		UsageFact: usageFact.Normalize(),
		CustomerQuote: billing.QuoteResult{
			LineItems:      snapshot.LineItems,
			TotalMicrousd:  customerCharge,
			PricingVersion: snapshot.PricingVersion,
		},
		ProviderQuote: billing.QuoteResult{
			LineItems:     snapshot.ProviderLineItems,
			TotalMicrousd: providerCost,
		},
		ChannelGroup:            channelGroup,
		CustomerPriceConfigured: true,
		CustomerCharge:          customerCharge,
		ProviderCost:            providerCost,
	}
}

func recordMediaJobConsumeLog(job MediaJob, result MediaJobBillingResult, now time.Time) {
	defer releaseMediaJobSpendBudgetReservation(job)
	if TelemetryDB() == nil {
		return
	}
	// The row written when the job was accepted becomes the charge: one row
	// per job, from "in progress" to its final amount.
	if pending := findPendingMediaJobLog(job); pending != nil {
		settled := buildMediaJobConsumeLog(job, result, now)
		if err := TelemetryDB().Transaction(func(tx *gorm.DB) error {
			if err := completePendingMediaJobLogTx(tx, pending, settled); err != nil {
				return err
			}
			return recordUsageSlicesForLogTx(tx, pending)
		}); err != nil {
			common.SysLog("failed to settle media job log: " + err.Error())
		}
		return
	}
	if mediaJobConsumeLogExists(job) {
		return
	}
	// The charge bypasses the batched consumer, so it adds its own usage
	// slice in the same transaction; usage pages read slices for whole hours.
	if err := TelemetryDB().Transaction(func(tx *gorm.DB) error {
		log := buildMediaJobConsumeLog(job, result, now)
		r := tx.Clauses(mediaLogConflict(tx, false)).Create(log)
		if r.Error != nil || r.RowsAffected != 1 {
			return r.Error
		}
		return recordUsageSlicesForLogTx(tx, log)
	}); err != nil {
		common.SysLog("failed to record media job consume log: " + err.Error())
	}
}

// Most IDs contain the exact partition key. Older external identifiers
// keep the legacy request-id lookup.
func mediaLogScope(tx *gorm.DB, requestID string) *gorm.DB {
	tx = tx.Where("request_id = ?", requestID)
	if id, err := ulid.ParseStrict(strings.TrimPrefix(requestID, common.RequestIDPrefix)); err == nil {
		tx = tx.Where("request_ts = ?", int64(id.Time()))
	}
	return tx
}

// jsonb patches stringify with spaces. Matching the compact serialization
// would silently miss a pending row after the first timing patch.
func mediaPendingSQL(tx *gorm.DB) string {
	if tx.Dialector.Name() == "postgres" {
		return "COALESCE(NULLIF(logs.other,''),'{}')::jsonb -> 'pending' = 'true'::jsonb"
	}
	return "json_extract(COALESCE(NULLIF(logs.other,''),'{}'), '$.pending') = 1"
}

func mergeMediaLogSQL(tx *gorm.DB, incoming string) string {
	if tx.Dialector.Name() == "postgres" {
		return "((COALESCE(NULLIF(logs.other,''),'{}')::jsonb - '" + provisionalLogTargetKey + "' - 'pending' - 'hold_microusd') || (" + incoming + ")::jsonb)::text"
	}
	return "json_patch(json_remove(COALESCE(NULLIF(logs.other,''),'{}'), '$." + provisionalLogTargetKey + "', '$.pending', '$.hold_microusd')," + incoming + ")"
}

// Submission routing and the billing projection can arrive in either order.
// A terminal media event owns billing columns, never route facts. A stale
// pending write cannot replace a final amount or resurrect expired details.
func mediaLogConflict(db *gorm.DB, pending bool) clause.OnConflict {
	cols := []string{"project_id", "payer_user_id", "user_id", "token_id", "type", "content", "model_name", "amount_microusd", "pricing_version", "line_items", "channel_id", "group", "session_id", "agent_id", "usage_fact", "rejection_reason"}
	updates := clause.AssignmentColumns(cols)
	updates = append(updates, clause.Assignment{Column: clause.Column{Name: "other"}, Value: gorm.Expr(mergeMediaLogSQL(db, "excluded.other"))})
	provisional := "json_extract(COALESCE(NULLIF(logs.other,''),'{}'), '$." + provisionalLogTargetKey + "') = 1"
	if db.Dialector.Name() == "postgres" {
		provisional = provisionalLogTargetSQL("logs.other")
	}
	where := "(logs.type = ? AND (" + provisional + "))"
	args := []any{LogTypeUnknown}
	if !pending {
		where += " OR (logs.type = ? AND " + mediaPendingSQL(db) + ")"
		args = append(args, LogTypeConsume)
	}
	return clause.OnConflict{Columns: []clause.Column{{Name: "request_ts"}, {Name: "public_id"}}, DoUpdates: updates, Where: clause.Where{Exprs: []clause.Expression{gorm.Expr(where, args...)}}}
}

// RecordMediaJobPendingLog writes a job's usage-log row as soon as the job is
// accepted, so the log shows it in progress with the amount held. It charges
// nothing and adds no usage slice; settlement or failure later completes the
// same row. A job already settled (a fast worker) is left alone.
func RecordMediaJobPendingLog(job MediaJob, now time.Time) {
	if TelemetryDB() == nil || strings.TrimSpace(job.RequestID) == "" {
		return
	}
	if _, err := ulid.ParseStrict(strings.TrimPrefix(job.RequestID, common.RequestIDPrefix)); err != nil && (mediaJobLogExists(job, LogTypeConsume) || mediaJobLogExists(job, LogTypeError)) {
		return
	}
	log := buildMediaJobPendingLog(job, now)
	if err := TelemetryDB().Clauses(mediaLogConflict(TelemetryDB(), true)).Create(log).Error; err != nil {
		common.SysLog("failed to record media job pending log: " + err.Error())
	}
}

func buildMediaJobPendingLog(job MediaJob, now time.Time) *Log {
	log := buildMediaJobConsumeLog(job, MediaJobBillingResult{}, now)
	log.Content = fmt.Sprintf("%s media job %s %s submitted", mediaJobSource(job), job.Kind, job.PublicID)
	log.LineItems = ""
	log.UsageFact = ""
	log.Other = mediaJobLogOther(job, nil, map[string]any{
		"pending":       true,
		"hold_microusd": int64(MediaJobHoldAmount(job)),
	})
	return log
}

// findPendingMediaJobLog is the job's in-progress row, if it has one.
func findPendingMediaJobLog(job MediaJob) *Log {
	if TelemetryDB() == nil || strings.TrimSpace(job.RequestID) == "" {
		return nil
	}
	var row Log
	err := mediaLogScope(TelemetryDB(), job.RequestID).Where("type = ? AND "+mediaPendingSQL(TelemetryDB()), LogTypeConsume).
		Order("id").First(&row).Error
	if err != nil {
		return nil
	}
	return &row
}

// completePendingMediaJobLogTx turns the in-progress row into final, keeping
// its id and the time the job was submitted; pending is updated in place.
func completePendingMediaJobLogTx(tx *gorm.DB, pending *Log, final *Log) error {
	updates := map[string]any{
		"type":             final.Type,
		"content":          final.Content,
		"amount_microusd":  final.AmountMicrousd,
		"pricing_version":  final.PricingVersion,
		"line_items":       final.LineItems,
		"channel_id":       final.ChannelId,
		"group":            final.Group,
		"other":            gorm.Expr(mergeMediaLogSQL(tx, "?"), final.Other),
		"usage_fact":       final.UsageFact,
		"rejection_reason": final.RejectionReason,
	}
	changed := tx.Model(&Log{}).Where("id = ? AND request_ts = ? AND type = ? AND "+mediaPendingSQL(tx), pending.Id, pending.RequestTS, LogTypeConsume).Updates(updates)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	pending.Type = final.Type
	pending.Content = final.Content
	pending.AmountMicrousd = final.AmountMicrousd
	pending.PricingVersion = final.PricingVersion
	pending.LineItems = final.LineItems
	pending.ChannelId = final.ChannelId
	pending.Group = final.Group
	pending.Other = final.Other
	pending.UsageFact = final.UsageFact
	pending.RejectionReason = final.RejectionReason
	return nil
}

// Attach only verified submission evidence. A returned customer hold is
// independent of any charge (or refund) on the original purchase.
func mediaJobLogOther(job MediaJob, cost *float64, extra map[string]any) string {
	other := map[string]any{"source": mediaJobSource(job), "media_job_id": job.PublicID, "kind": job.Kind}
	// An artifact being ready does not prove that the client downloaded it.
	switch {
	case extra["pending"] == true:
		other["generation_status"] = "pending"
		other["client_action"] = "poll"
	case extra["refunded"] == true:
		other["generation_status"] = "failed"
		other["client_action"] = "check_result"
	default:
		other["generation_status"] = "succeeded"
	}
	for k, v := range extra {
		other[k] = v
	}
	op := job.OperationInfo()
	if op != nil && op.Dispatch != nil {
		d := *op.Dispatch
		if d.CostState != "reported" && cost != nil && *cost >= 0 {
			d.CostUSD = cost
			d.CostState = "estimated"
		}
		if facts, ok := mediaJobSnapshotFacts(job, MediaJobProviderFactsSnapshotKey); ok {
			if facts.ProviderCostUSD != nil && *facts.ProviderCostUSD >= 0 {
				d.CostUSD = facts.ProviderCostUSD
				d.CostState = "reported"
			}
			if facts.OutputTokens > 0 {
				d.HasUsage = true
				d.Output = int(facts.OutputTokens)
				d.UsageSource = &dto.UsageMeasurement{Input: dto.UsageSourceUnavailable, Output: dto.UsageSourceProvider}
			}
		}
		if d.CostState == "pending" && job.ErrorCode == "receipt_unverified" {
			d.CostState = "unknown"
		}
		d.Generated = len(op.Files) > 0 || job.ArtifactFileID != ""
		d.Complete = job.Status == MediaJobStatusSucceeded || extra == nil && d.Generated
		other["admin_info"] = map[string]any{"dispatches": []dto.Dispatch{d}, "media_phase": op.Phase}
	}
	return common.MapToJsonStr(other)
}

func buildMediaJobConsumeLog(job MediaJob, result MediaJobBillingResult, now time.Time) *Log {
	tokenID := 0
	if job.TokenID != nil {
		tokenID = *job.TokenID
	}
	channelID := 0
	if job.ChannelID != nil {
		channelID = *job.ChannelID
	}
	lineItems := common.GetJsonString(result.CustomerQuote.LineItems)
	return &Log{
		ProjectID: job.ProjectID, PayerUserID: job.BillingUserID(),
		UserId:         job.ActorID(),
		RequestID:      job.RequestID,
		CreatedAt:      now.Unix(),
		Type:           LogTypeConsume,
		Content:        fmt.Sprintf("%s media job %s %s", mediaJobSource(job), job.Kind, job.PublicID),
		ModelName:      job.ModelName,
		AmountMicrousd: result.CustomerCharge,
		PricingVersion: result.CustomerQuote.PricingVersion,
		LineItems:      lineItems,
		ChannelId:      channelID,
		TokenId:        tokenID,
		Group:          result.ChannelGroup,
		SessionID:      job.SessionID,
		AgentID:        job.AgentID,
		Other:          mediaJobLogOther(job, result.UsageFact.ProviderCostUSD, nil),
		UsageFact:      result.UsageFact.JSONString(),
	}
}

// RecordMediaJobFailureLog shows a job that failed after it was accepted in
// the usage log the way a failed request shows: an error row that charged
// nothing, its hold returned. Without it such a job leaves no trace in the
// log. The worker calls it; a submission refused synchronously logs its
// error through the request instead.
func RecordMediaJobFailureLog(jobID uint, now time.Time) {
	if TelemetryDB() == nil || CoreDB() == nil {
		return
	}
	var job MediaJob
	if err := CoreDB().First(&job, jobID).Error; err != nil {
		return
	}
	pending := findPendingMediaJobLog(job)
	// A submission the provider refused outright already logged its error
	// under the same request id.
	if pending == nil && (mediaJobLogExists(job, LogTypeError) || mediaJobLogExists(job, LogTypeConsume)) {
		return
	}
	tokenID := 0
	if job.TokenID != nil {
		tokenID = *job.TokenID
	}
	channelID := 0
	if job.ChannelID != nil {
		channelID = *job.ChannelID
	}
	log := &Log{
		ProjectID: job.ProjectID, PayerUserID: job.BillingUserID(),
		UserId:          job.ActorID(),
		RequestID:       job.RequestID,
		CreatedAt:       normalizeMediaJobTime(now).Unix(),
		Type:            LogTypeError,
		RejectionReason: truncateMediaJobString(job.ErrorCode, 64),
		Content:         fmt.Sprintf("%s media job %s %s failed", mediaJobSource(job), job.Kind, job.PublicID),
		ModelName:       job.ModelName,
		ChannelId:       channelID,
		TokenId:         tokenID,
		SessionID:       job.SessionID,
		AgentID:         job.AgentID,
		Other: mediaJobLogOther(job, nil, map[string]any{
			"refunded":               true,
			"any_provider_attempted": MediaJobProviderExecuted(job),
			"hold_microusd":          int64(MediaJobHoldAmount(job)),
			"error_code":             job.ErrorCode,
			"error_message":          job.ErrorMessage,
		}),
	}
	if err := TelemetryDB().Transaction(func(tx *gorm.DB) error {
		if pending != nil {
			// The in-progress row becomes the failure: one row per job.
			if err := completePendingMediaJobLogTx(tx, pending, log); err != nil {
				return err
			}
			return recordUsageSlicesForLogTx(tx, pending)
		}
		r := tx.Clauses(mediaLogConflict(tx, false)).Create(log)
		if r.Error != nil || r.RowsAffected != 1 {
			return r.Error
		}
		return recordUsageSlicesForLogTx(tx, log)
	}); err != nil {
		common.SysLog("failed to record media job failure log: " + err.Error())
	}
}

func mediaJobConsumeLogExists(job MediaJob) bool {
	return mediaJobLogExists(job, LogTypeConsume)
}

func mediaJobLogExists(job MediaJob, logType int) bool {
	if TelemetryDB() == nil {
		return false
	}
	tx := TelemetryDB().Model(&Log{}).Where("type = ?", logType)
	if job.RequestID != "" {
		tx = mediaLogScope(tx, job.RequestID)
	} else if job.PublicID != "" {
		tx = tx.Where("content LIKE ?", "%"+job.PublicID+"%")
	} else {
		return false
	}
	var count int64
	if err := tx.Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func ReleaseMediaJobSpendBudgetReservation(job MediaJob) {
	if modernMediaBilling() {
		return
	}
	requestID := mediaJobSpendBudgetRequestID(job)
	if requestID == "" {
		return
	}
	tokenID := 0
	if job.TokenID != nil {
		tokenID = *job.TokenID
	}
	if err := ReleaseSpendBudgetReservation(SpendBudgetChargeInput{
		ProjectID: job.ProjectID, PayerUserID: job.BillingUserID(), ActorUserID: job.ActorID(),
		UserID:    job.BillingUserID(),
		TokenID:   tokenID,
		RequestID: requestID,
	}); err != nil {
		common.SysLog("failed to release media job spend budget reservation: " + err.Error())
	}
}

func releaseMediaJobSpendBudgetReservation(job MediaJob) {
	ReleaseMediaJobSpendBudgetReservation(job)
}

func billingUsageFromMediaFact(fact usagepkg.Fact) billing.Usage {
	fact = fact.Normalize()
	out := billing.Usage{InputTokens: int64(fact.PromptTokens), OutputTokens: int64(fact.CompletionTokens)}
	for _, dimension := range fact.Dimensions {
		if dimension.Quantity <= 0 {
			continue
		}
		switch dimension.Name {
		case usagepkg.DimensionImageInput:
			out.ImageInputTokens += dimension.Quantity
			out.InputTokens = max(0, out.InputTokens-dimension.Quantity)
		case usagepkg.DimensionImageOutput:
			out.ImageOutputTokens += dimension.Quantity
			out.OutputTokens = max(0, out.OutputTokens-dimension.Quantity)
		case usagepkg.DimensionRequest:
			out.RequestCount += dimension.Quantity
		case usagepkg.DimensionSecond:
			out.Seconds += dimension.Quantity
		}
	}
	if units := fact.MediaUnits; units != nil && units.ProviderUnit == MediaJobKindVideo {
		// A video job prices through its own usage so resolution tiers, token
		// counts and provider-reported costs apply; the flat second line is
		// what videoLines falls back to.
		out.Video = &billing.VideoUsage{
			Seconds:          units.VideoSeconds,
			Resolution:       units.ResolutionTier,
			OutputTokens:     units.OutputTokens,
			ProviderCostUSD:  units.ReportedCostUSD,
			Audio:            units.Audio,
			ReferenceSeconds: units.ReferenceSeconds,
		}
		out.Seconds = 0
	}
	return out
}

func firstPositiveInt64Field(fields map[string]any, keys ...string) int64 {
	for _, key := range keys {
		if value, ok := fields[key]; ok {
			if parsed, ok := int64FromAny(value); ok && parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

func firstStringField(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := fields[key]; ok {
			if parsed := strings.TrimSpace(fmt.Sprint(value)); parsed != "" && parsed != "<nil>" {
				return parsed
			}
		}
	}
	return ""
}

func int64FromAny(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err == nil {
			return parsed, true
		}
		floatValue, err := typed.Float64()
		return int64(floatValue), err == nil
	default:
		return 0, false
	}
}
