package service

import (
	"context"
	"encoding/json"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"net/http"
	"time"
)

type nestedTask struct {
	ID      string `json:"id"`
	TaskID  string `json:"task_id"`
	Status  string `json:"status"`
	Billing string `json:"billing_status"`
	Result  struct {
		Images []struct {
			URL []string `json:"url"`
		} `json:"images"`
	} `json:"result"`
	Usage *dto.Usage `json:"usage"`
}

func (r *mediaTaskResult) nested(raw []byte, fixed bool, submit bool) error {
	var envelope struct {
		Data json.RawMessage `json:"data"`
		Code int             `json:"code"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Code != 0 && envelope.Code != 200 {
		return ErrMediaReceiptUnknown
	}
	if submit {
		var jobs []nestedTask
		if json.Unmarshal(envelope.Data, &jobs) != nil || len(jobs) != 1 || jobs[0].TaskID == "" || jobs[0].Status != "submitted" {
			return ErrMediaReceiptUnknown
		}
		r.ID, r.Status = jobs[0].TaskID, "submitted"
		return nil
	}
	var data nestedTask
	if json.Unmarshal(envelope.Data, &data) != nil || data.ID == "" || data.Status == "" {
		return ErrMediaReceiptUnknown
	}
	r.ID, r.Status = data.ID, data.Status
	switch data.Status {
	case "completed":
	case "pending", "submitted", "queued", "running", "processing", "in_progress", "failed", "canceled", "cancelled", "error", "rejected":
		return nil
	default:
		return ErrMediaReceiptUnknown
	}
	if data.Billing != "settled" {
		return ErrMediaReceiptUnknown
	}
	for _, item := range data.Result.Images {
		for _, src := range item.URL {
			if src == "" {
				return ErrMediaArtifactInvalid
			}
			r.Data = append(r.Data, mediaTaskOutput{URL: src})
		}
	}
	if !fixed {
		u := data.Usage
		if u == nil || u.OutputTokensDetails == nil || u.OutputTokensDetails.ImageTokens < 1 || u.OutputTokensDetails.ImageTokens > u.OutputTokens || u.InputTokens < 0 || u.InputTokens > 10000000 || u.OutputTokens > 10000000 {
			return ErrMediaArtifactInvalid
		}
		u.PromptTokens, u.CompletionTokens = u.InputTokens, u.OutputTokens
		if u.InputTokensDetails != nil {
			u.PromptTokensDetails = *u.InputTokensDetails
		}
		u.CompletionTokenDetails = *u.OutputTokensDetails
		if u.PromptTokensDetails.ImageTokens < 0 || u.PromptTokensDetails.ImageTokens > u.InputTokens {
			return ErrMediaArtifactInvalid
		}
		r.Usage = u
	}
	return nil
}

// WaitNestedImage is only for probes and calls with an existing parent.
// Normal requests use durable media jobs. Poll only the original task.
func WaitNestedImage(ctx context.Context, origin, key string, rule dto.MediaTaskRule, raw []byte) ([]byte, error) {
	var receipt mediaTaskResult
	if err := receipt.nested(raw, rule.FixedImage(), true); err != nil {
		return nil, err
	}
	endpoint, err := MediaTaskEndpoint(&model.MediaOperation{BoundOrigin: origin, StatusPath: rule.StatusPath}, receipt.ID, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	client := *GetRelayHttpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, err := readTaskBytes(resp.Body, 2<<20)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			continue
		}
		var result mediaTaskResult
		if err := result.nested(body, rule.FixedImage(), false); err != nil {
			if err == ErrMediaReceiptUnknown {
				continue
			}
			return nil, err
		}
		if result.ID != receipt.ID {
			return nil, ErrMediaReceiptUnknown
		}
		switch result.Status {
		case "completed":
			images := make([]dto.ImageData, 0, len(result.Data))
			for _, out := range result.Data {
				images = append(images, dto.ImageData{Url: out.URL})
			}
			return json.Marshal(struct {
				Data  []dto.ImageData `json:"data"`
				Usage *dto.Usage      `json:"usage,omitempty"`
			}{images, result.Usage})
		case "failed", "cancelled", "canceled", "error", "rejected":
			return nil, ErrMediaGenerationFailed
		}
	}
}
