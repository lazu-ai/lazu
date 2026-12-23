package service

import (
	"encoding/json"
	"github.com/lazu-ai/lazu/internal/dto"
	"testing"
)

func TestNestedImageReceipt(t *testing.T) {
	var got mediaTaskResult
	if err := got.nested([]byte(`{"code":200,"data":[{"task_id":"task_1","status":"submitted"}]}`), false, true); err != nil || got.ID != "task_1" || len(got.Data) != 0 {
		t.Fatalf("submission %+v %v", got, err)
	}
	raw := []byte(`{"data":{"id":"task_1","status":"completed","billing_status":"settled","cost":0.05,"result":{"images":[{"url":["https://example.org/a","https://example.org/b"]}]},"usage":{"input_tokens":2272,"input_tokens_details":{"image_tokens":2240},"output_tokens":2240,"output_tokens_details":{"image_tokens":2240}}}}`)
	got = mediaTaskResult{}
	if err := got.nested(raw, false, false); err != nil || len(got.Data) != 2 || got.Usage.PromptTokensDetails.ImageTokens != 2240 || got.Usage.CompletionTokenDetails.ImageTokens != 2240 {
		t.Fatalf("poll %+v %v", got, err)
	}
	for _, bad := range []string{`{"data":{"status":"completed"}}`, `{"data":{"id":"a","status":"completed","billing_status":"held"}}`, `{"data":{"id":"a","status":"completed","billing_status":"settled"}}`} {
		if got.nested([]byte(bad), false, false) == nil {
			t.Fatal(bad)
		}
	}
}
func TestNestedImageConversion(t *testing.T) {
	for _, tt := range []struct {
		profile, raw string
		ok           bool
	}{
		{"flash-lite", `{"resolution":"2K"}`, false}, {"flash", `{"resolution":"4K","size":"3:2"}`, true},
		{"banana-2.1", `{"n":2,"resolution":"2k","image":["https://example.org/a"]}`, true},
		{"banana-2.1-ext", `{"n":2}`, false}, {"banana-2.1-ext", `{"size":"1:8","resolution":"4K"}`, false},
		{"banana-3-ext", `{"size":"16:9","image_search":true,"background":"transparent","output_format":"png"}`, true},
		{"banana-3", `{"google_image_search":true}`, false}, {"banana-3", `{"image_urls":["https://example.org/a"],"media_resolution":"high","thinking_level":"minimal"}`, true},
		{"flash-ext", `{"official_fallback":true}`, false}, {"flash-lite-ext", `{"size":"1024x1024"}`, true},
	} {
		var req dto.ImageRequest
		if err := json.Unmarshal([]byte(tt.raw), &req); err != nil {
			t.Fatal(err)
		}
		req.Prompt = "sample"
		out, err := (dto.MediaTaskRule{ImageProfile: tt.profile}).ConvertNestedImage(req, nil, false)
		if (err == nil) != tt.ok {
			t.Errorf("%s %v", tt.raw, err)
		}
		if tt.profile == "banana-3-ext" && (out.Aspect != "16:9" || out.Size != "" || !out.SearchExt) {
			t.Errorf("%+v", out)
		}
	}
}
