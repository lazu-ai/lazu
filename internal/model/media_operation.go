package model

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	MediaImageNested = "nested"
	MediaImageFixed  = "nested-fixed"
	MediaImageGemini = "gemini"
	MediaImageImagen = "imagen"
)

// MediaOperation is a server-owned checkpoint, never decoded from the
// caller's JSON. Its only binary references are protected file IDs. The
// input and provider credentials do not belong here.
type MediaOperation struct {
	DebitUSDPath    string        `json:"debit_usd_path,omitempty"`
	RefundUSDPath   string        `json:"refund_usd_path,omitempty"`
	Dispatch        *dto.Dispatch `json:"dispatch,omitempty"`
	CancelPath      string        `json:"cancel_path,omitempty"`
	CancelSentAt    int64         `json:"cancel_sent_at,omitempty"`
	Discount        *PlanDiscount `json:"discount,omitempty"`
	Rates           *MediaRates   `json:"rates,omitempty"`
	ReferenceImages int           `json:"reference_images,omitempty"`
	Layer           bool          `json:"layer,omitempty"`
	Endpoint        string        `json:"endpoint"`
	Fingerprint     string        `json:"fingerprint"`
	Created         int64         `json:"created,omitempty"`
	ImageProtocol   string        `json:"image_protocol,omitempty"`
	ImageUsage      *dto.Usage    `json:"image_usage,omitempty"`
	Format          string        `json:"format,omitempty"`
	Phase           string        `json:"phase"`
	BoundOrigin     string        `json:"origin,omitempty"`
	StatusPath      string        `json:"status_path,omitempty"`
	LookupPath      string        `json:"lookup_path,omitempty"`
	Files           []MediaOutput `json:"files,omitempty"`
	SubmittedAt     int64         `json:"submitted_at,omitempty"`
	OutputCount     int           `json:"output_count,omitempty"`
	RequestedCount  int           `json:"requested_count,omitempty"`
	InputTokens     int           `json:"input_tokens,omitempty"`
	OutputTokens    int           `json:"output_tokens,omitempty"`
	Seconds         int64         `json:"seconds,omitempty"`
}

type MediaOutput struct {
	Inline        bool   `json:"inline,omitempty"`
	HasSize       bool   `json:"has_size,omitempty"`
	SealedDetails string `json:"sealed_details,omitempty"`
	Index         int    `json:"index"`
	FileID        string `json:"file_id"`
	MIME          string `json:"mime"`
	Bytes         int64  `json:"bytes"`
	SHA256        string `json:"sha256"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
}

// ImageDetails contains only the optional fields needed to reconstruct an
// image reply. Treat even layer labels as private generated content.
type ImageDetails struct {
	RevisedPrompt string             `json:"revised_prompt,omitempty"`
	ZIndex        *int               `json:"z_index,omitempty"`
	BoundingBox   map[string]float64 `json:"bounding_box,omitempty"`
	Name          string             `json:"name,omitempty"`
	Description   string             `json:"description,omitempty"`
}

// Bind the ciphertext to the private storage key. The operation alone is
// insufficient to recover text after the corresponding file is removed.
func imageDetailsCipher(file File) (cipher.AEAD, error) {
	key, err := channelKeyMaterial("lazu/image-details/v1/" + file.StorageKey)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (out *MediaOutput) SealDetails(file File, details ImageDetails) error {
	if details.RevisedPrompt == "" && details.ZIndex == nil && len(details.BoundingBox) == 0 && details.Name == "" && details.Description == "" {
		return nil
	}
	raw, err := json.Marshal(details)
	if err != nil || len(raw) > 32<<10 {
		return errors.New("invalid image details")
	}
	aead, err := imageDetailsCipher(file)
	if err != nil {
		return err
	}
	out.SealedDetails = base64.RawStdEncoding.EncodeToString(aead.Seal(nil, nil, raw, []byte(file.ID)))
	return nil
}

func (out MediaOutput) OpenDetails(file File, details *ImageDetails) error {
	if len(out.SealedDetails) == 0 {
		return nil
	}
	aead, err := imageDetailsCipher(file)
	if err != nil {
		return err
	}
	sealed, err := base64.RawStdEncoding.DecodeString(out.SealedDetails)
	if err != nil {
		return err
	}
	raw, err := aead.Open(nil, nil, sealed, []byte(file.ID))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, details)
}

var ErrMediaSubmissionBusy = errors.New("no media submission slot")
var ErrMediaOperationConflict = errors.New("idempotency key is already associated with another request")

func (job MediaJob) OperationInfo() *MediaOperation {
	if len(job.Operation) == 0 {
		return nil
	}
	var op MediaOperation
	if json.Unmarshal(job.Operation, &op) != nil || op.Endpoint == "" || op.Fingerprint == "" {
		return nil
	}
	return &op
}

func (op *MediaOperation) snapshot() JSONValue {
	if op == nil {
		return nil
	}
	b, _ := common.Marshal(op)
	return b
}

// Use the existing unique public ID index for the atomic insert. Omitted
// keys always get a new ID, even when the entire payload is identical.
func (input *CreateMediaJobInput) SetOperation(key string, op MediaOperation) error {
	if !input.DeferProcessing || len(key) > 128 || strings.TrimSpace(key) != key || op.Endpoint == "" || op.Fingerprint == "" {
		return errors.New("invalid media operation")
	}
	for _, c := range key {
		if c < 0x21 || c > 0x7e {
			return errors.New("invalid idempotency key")
		}
	}
	input.operationID = ""
	op.Phase = "reserved"
	input.operation = op.snapshot()
	if key != "" {
		scope := fmt.Sprintf("media/v1/%d/%d/%d/%d/%s/%s", input.ProjectID, input.UserID, input.ActorUserID, input.TokenID, op.Endpoint, key)
		digest := sha256.Sum256([]byte(scope))
		input.operationID = "mjob_" + hex.EncodeToString(digest[:20])
	}
	return nil
}

func (input CreateMediaJobInput) insertOperation(row *MediaJob) (*MediaJob, error) {
	row.Operation = input.operation
	if input.operationID == "" {
		if input.TryStart != nil && !input.TryStart() {
			return nil, ErrMediaSubmissionBusy
		}
		if err := CoreDB().Create(row).Error; err != nil {
			return nil, err
		}
		return row, nil
	}
	row.PublicID = input.operationID
	// A brief transaction ensures that a refused submission never becomes a
	// visible intent, while concurrent replays wait only for this insert.
	created := false
	err := CoreDB().Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "public_id"}}, DoNothing: true}).Create(row)
		if result.Error != nil {
			return result.Error
		}
		created = result.RowsAffected == 1
		if created && input.TryStart != nil && !input.TryStart() {
			return ErrMediaSubmissionBusy
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if created {
		return row, nil
	}
	var existing MediaJob
	if err := CoreDB().Where("public_id = ? AND user_id = ?", input.operationID, input.UserID).First(&existing).Error; err != nil {
		return nil, err
	}
	op, expected := existing.OperationInfo(), row.OperationInfo()
	if existing.ProjectID != row.ProjectID || existing.ActorUserID != row.ActorUserID || existing.ModelName != row.ModelName || existing.Kind != row.Kind ||
		!sameMediaToken(row.TokenID, existing.TokenID) || op == nil || expected == nil || op.Endpoint != expected.Endpoint || op.Fingerprint != expected.Fingerprint {
		return nil, ErrMediaOperationConflict
	}
	existing.Reused = true
	return &existing, nil
}

func sameMediaToken(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// BindPrecreatedMediaOperation consumes the single submission right of a
// previously authorized extension job. A worker claim cannot create it.
func (job *MediaJob) BindPrecreatedMediaOperation(op MediaOperation) error {
	op.Phase = "reserved"
	raw := op.snapshot()
	r := job.owned(CoreDB()).Where("operation IS NULL AND attempts = 0 AND upstream_job_id = '' AND started_at = 0").Update("operation", raw)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 1 {
		job.Operation = raw
		return nil
	}
	var current MediaJob
	if err := CoreDB().Where("id = ? AND user_id = ?", job.ID, job.UserID).First(&current).Error; err != nil {
		return err
	}
	prev := current.OperationInfo()
	if prev == nil || prev.Endpoint != op.Endpoint || prev.Fingerprint != op.Fingerprint {
		return ErrMediaOperationConflict
	}
	*job = current
	job.Reused = true
	return nil
}

// Pin the selected identity with the submission intent. In the absence of a
// trace or receipt the intent alone is not evidence of a network send.
func (op *MediaOperation) BeginSubmission(now time.Time, model string, channelID, slot int) {
	op.Phase = "submitting"
	op.SubmittedAt = now.Unix()
	op.Dispatch = &dto.Dispatch{Sequence: 1, Started: now, ChannelID: channelID, KeyIndex: slot, Model: model, Protocol: op.Endpoint, CostState: "unknown"}
}

// A verified lookup can outlive the process that sent the request. It
// confirms acceptance, but cannot reconstruct the original HTTP response.
func (op *MediaOperation) ConfirmReceipt() {
	if d := op.Dispatch; d != nil {
		d.ReceiptConfirmed = true
		if d.CostState == "unknown" {
			d.CostState = "pending"
		}
	}
}

// OperationCheckpoint fences asynchronous recovery by claim generation.
// A response to an expired claimant cannot replace a completed result.
func (job *MediaJob) OperationCheckpoint(op *MediaOperation, upstreamID string, runnable bool) error {
	prev := job.OperationInfo()
	if prev == nil || op == nil || prev.Fingerprint != op.Fingerprint || prev.Endpoint != op.Endpoint || job.UpstreamJobID != "" && upstreamID != "" && job.UpstreamJobID != upstreamID || len(upstreamID) > 191 {
		return ErrMediaOperationConflict
	}
	// An out-of-order receipt cannot erase files or move storage back
	// to the accepted state. The compare below also fences two copies of
	// the same claim which saw the same original phase.
	if prev.Phase == "stored" || (prev.Phase == "storing" && op.Phase == "accepted") || len(op.Files) < len(prev.Files) || len(op.Files) > 17 {
		return ErrMediaOperationConflict
	}
	for _, saved := range prev.Files {
		if !slices.Contains(op.Files, saved) {
			return ErrMediaOperationConflict
		}
	}
	if upstreamID == "" {
		upstreamID = job.UpstreamJobID
	}
	next := op.snapshot()
	patch := map[string]any{"operation": next, "upstream_job_id": upstreamID, "error_code": "", "error_message": ""}
	if runnable {
		patch["next_poll_at"] = time.Now().Unix()
		patch["locked_at"] = 0
		patch["status"] = MediaJobStatusPending
	}
	result := job.owned(CoreDB()).Where("upstream_job_id = ? AND CAST(operation AS TEXT) = ?", job.UpstreamJobID, string(job.Operation)).Updates(patch)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrMediaJobLeaseLost
	}
	job.Operation = next
	job.UpstreamJobID = upstreamID
	return nil
}

func (job MediaJob) RequestCancellation(now time.Time) error {
	r := CoreDB().Model(&MediaJob{}).Where("id = ? AND status IN ? AND cancel_requested_at = 0", job.ID, []string{MediaJobStatusPending, MediaJobStatusRunning}).Update("cancel_requested_at", now.Unix())
	return r.Error
}

// Park uncertain submissions without interpreting an HTTP timeout as a free
// or failed generation. They remain visible and have a finite review date.
func (job MediaJob) AwaitReceipt(now time.Time, code string, until time.Time) error {
	if !until.After(now) {
		return gorm.ErrInvalidData
	}
	result := job.owned(CoreDB()).Updates(map[string]any{"error_code": code, "error_message": "Generation is awaiting confirmation. No replacement was submitted.", "locked_at": 0, "next_poll_at": until.Unix()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrMediaJobLeaseLost
	}
	common.IncrementOperationalCounter("media.receipt.pending")
	return nil
}

// Waiting clients do not reload request snapshots, prices or encrypted
// credentials on every tick. Recheck the principal on both reads.
func ReadMediaJobProgress(ctx context.Context, previous *MediaJob, user int, principal ProjectPrincipal) (*MediaJob, error) {
	var summary MediaJob
	query := func() *gorm.DB {
		return requestResourceScope(CoreDB().WithContext(ctx), user, []ProjectPrincipal{principal}).Where("public_id = ?", previous.PublicID)
	}
	if err := query().Select("id", "status", "updated_at").First(&summary).Error; err != nil {
		return nil, err
	}
	if summary.ID != previous.ID {
		return nil, ErrProjectForbidden
	}
	if summary.Status == previous.Status && summary.UpdatedAt.Equal(previous.UpdatedAt) {
		return previous, nil
	}
	var row MediaJob
	if err := query().First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}
