package model

import (
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/pkg/billing"
	"testing"
)

func TestNestedImageQuote(t *testing.T) {
	u := &dto.Usage{PromptTokens: 298, CompletionTokens: 2146}
	u.PromptTokensDetails.ImageTokens = 280
	u.CompletionTokenDetails.ImageTokens = 1680
	op := MediaOperation{Fingerprint: "x", Endpoint: "image", ImageProtocol: MediaImageNested, ImageUsage: u, RequestedCount: 1}
	j := MediaJob{Kind: MediaJobKindImage, ModelName: "example", Operation: op.snapshot()}
	a, b, c := billing.USD(1.5), billing.USD(7.5), billing.USD(30)
	rate := mediaRate{Input: &a, Output: &b, ImageInput: &a, ImageOutput: &c}
	quote := rate.quote(mediaJobUsageFactFor(j, 1, true))
	if quote.TotalMicrousd != 54342 || len(quote.MissingPriceDimensions) > 0 {
		t.Fatalf("%+v", quote)
	}
	fixed := billing.USD(.025)
	op.ImageProtocol = MediaImageFixed
	op.ImageUsage = nil
	j.Operation = op.snapshot()
	if q := (mediaRate{Request: &fixed, PerRequest: true}).quote(mediaJobUsageFactFor(j, 1, true)); q.TotalMicrousd != 25000 {
		t.Fatalf("%+v", q)
	}
}
