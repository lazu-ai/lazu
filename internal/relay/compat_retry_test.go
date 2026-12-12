package relay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"

	"github.com/lazu-ai/lazu/internal/relay/channel"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/types"
)

type stubCompatAdaptor struct {
	channel.BaseAdaptor
	responses []*http.Response
	seen      []string
}

func (a *stubCompatAdaptor) DoRequest(_ *gin.Context, _ *relaycommon.RelayInfo, requestBody io.Reader) (any, error) {
	raw, err := io.ReadAll(requestBody)
	if err != nil {
		return nil, err
	}
	a.seen = append(a.seen, string(raw))
	idx := len(a.seen) - 1
	if idx >= len(a.responses) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"id":"ok"}`)),
		}, nil
	}
	return a.responses[idx], nil
}

func makeJSONResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestStripEncryptedReasoningItems(t *testing.T) {
	original := []byte(`{"model":"gpt-6.1-sol","store":false,"include":["reasoning.encrypted_content"],"prompt_cache_key":"thread-1","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"gAAA...ACk="},{"type":"function_call","call_id":"call_1","name":"exec","arguments":"{}"},{"type":"function_call_output","call_id":"call_1","output":"ok"},{"type":"reasoning","id":"rs_2","summary":[{"type":"summary_text","text":"s"}],"encrypted_content":"gBBB...XYZ="},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}]}`)
	origCopy := string(original)

	patched, ok := stripEncryptedReasoningItems(original)
	if !ok {
		t.Fatal("expected encrypted reasoning items to be stripped")
	}
	if string(original) != origCopy {
		t.Fatal("original body slice was mutated in place")
	}
	if got := gjson.GetBytes(patched, "include.0").Str; got != "reasoning.encrypted_content" {
		t.Fatalf("include was altered: %q", got)
	}
	if got := gjson.GetBytes(patched, "prompt_cache_key").Str; got != "thread-1" {
		t.Fatalf("prompt_cache_key was altered: %q", got)
	}
	items := gjson.GetBytes(patched, "input").Array()
	if len(items) != 4 {
		t.Fatalf("len(input) = %d, want 4: %s", len(items), string(patched))
	}
	for i, it := range items {
		if it.Get("type").Str == "reasoning" {
			t.Fatalf("unexpected reasoning item at index %d: %s", i, it.Raw)
		}
	}

	// Second pass should report no changes.
	if _, changed := stripEncryptedReasoningItems(patched); changed {
		t.Fatal("expected no change when no encrypted reasoning items remain")
	}
}

func TestDowngradeMinimalReasoningEffort(t *testing.T) {
	chat := []byte(`{"model":"gpt-6.2-sol","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal"}`)
	chatCopy := string(chat)
	patched, ok := downgradeMinimalReasoningEffort(chat)
	if !ok {
		t.Fatal("expected minimal reasoning_effort to be downgraded")
	}
	if string(chat) != chatCopy {
		t.Fatal("chat body slice was mutated in place")
	}
	if got := gjson.GetBytes(patched, "reasoning_effort").Str; got != "low" {
		t.Fatalf("reasoning_effort = %q, want low", got)
	}

	resp := []byte(`{"model":"gpt-6.2-sol","input":"hi","reasoning":{"effort":"minimal","summary":"auto"}}`)
	patchedResp, ok := downgradeMinimalReasoningEffort(resp)
	if !ok {
		t.Fatal("expected minimal reasoning.effort to be downgraded")
	}
	if got := gjson.GetBytes(patchedResp, "reasoning.effort").Str; got != "low" {
		t.Fatalf("reasoning.effort = %q, want low", got)
	}
	if got := gjson.GetBytes(patchedResp, "reasoning.summary").Str; got != "auto" {
		t.Fatalf("reasoning.summary = %q, want auto", got)
	}

	// Non-minimal levels stay untouched.
	for _, keep := range []string{
		`{"model":"gpt-6.2-sol","reasoning_effort":"none"}`,
		`{"model":"gpt-6.2-sol","reasoning_effort":"low"}`,
		`{"model":"gpt-6.2-sol","reasoning":{"effort":"xhigh"}}`,
	} {
		if _, changed := downgradeMinimalReasoningEffort([]byte(keep)); changed {
			t.Fatalf("unexpected change for %s", keep)
		}
	}
}

func TestDoRequestWithCompatRetry_StripsUnverifiableEncryptedContent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	adaptor := &stubCompatAdaptor{
		responses: []*http.Response{
			makeJSONResponse(http.StatusBadRequest, `{"error":{"code":"thinking_signature_invalid","message":"The encrypted content gAAA...ACk= could not be verified. Reason: Encrypted content could not be decrypted or parsed.","type":"invalid_request_error"}}`),
			makeJSONResponse(http.StatusOK, `{"id":"resp_ok"}`),
		},
	}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 106}}
	body := []byte(`{"model":"gpt-6.1-sol","store":false,"include":["reasoning.encrypted_content"],"input":[{"type":"reasoning","id":"rs_old","summary":[],"encrypted_content":"gAAA...ACk="},{"type":"message","role":"user","content":[{"type":"input_text","text":"review impl-r3"}]}]}`)

	resp, lazuErr := doRequestWithCompatRetry(c, info, adaptor, body, true)
	if lazuErr != nil {
		t.Fatalf("unexpected error: %v", lazuErr)
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected response: %v", resp)
	}
	defer resp.Body.Close()

	if len(adaptor.seen) != 2 {
		t.Fatalf("attempts = %d, want 2", len(adaptor.seen))
	}
	if got := len(gjson.Get(adaptor.seen[1], "input").Array()); got != 1 {
		t.Fatalf("retried input len = %d, want 1: %s", got, adaptor.seen[1])
	}
	if got := gjson.Get(adaptor.seen[1], "input.0.role").Str; got != "user" {
		t.Fatalf("retried input[0].role = %q, want user", got)
	}
}

func TestDoRequestWithCompatRetry_DowngradesMinimalEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	adaptor := &stubCompatAdaptor{
		responses: []*http.Response{
			makeJSONResponse(http.StatusBadRequest, `{"error":{"message":"level \"minimal\" not supported, valid levels: low, medium, high, xhigh, max","type":"invalid_request_error"}}`),
			makeJSONResponse(http.StatusOK, `{"id":"chatcmpl_ok"}`),
		},
	}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 106}, ReasoningEffort: "minimal"}
	body := []byte(`{"model":"gpt-6.2-sol","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal"}`)

	resp, lazuErr := doRequestWithCompatRetry(c, info, adaptor, body, false)
	if lazuErr != nil {
		t.Fatalf("unexpected error: %v", lazuErr)
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected response: %v", resp)
	}
	defer resp.Body.Close()

	if len(adaptor.seen) != 2 {
		t.Fatalf("attempts = %d, want 2", len(adaptor.seen))
	}
	if got := gjson.Get(adaptor.seen[1], "reasoning_effort").Str; got != "low" {
		t.Fatalf("retried reasoning_effort = %q, want low", got)
	}
	if info.ReasoningEffort != "low" {
		t.Fatalf("info.ReasoningEffort = %q, want low", info.ReasoningEffort)
	}
}

func TestDoRequestWithCompatRetry_BothRewritesInSingleRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	adaptor := &stubCompatAdaptor{
		responses: []*http.Response{
			makeJSONResponse(http.StatusBadRequest, `{"error":{"message":"level \"minimal\" not supported, valid levels: low, medium, high, xhigh, max","type":"invalid_request_error"}}`),
			makeJSONResponse(http.StatusBadRequest, `{"error":{"code":"thinking_signature_invalid","message":"Encrypted content could not be decrypted","type":"invalid_request_error"}}`),
			makeJSONResponse(http.StatusOK, `{"id":"resp_ok"}`),
		},
	}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 106}, ReasoningEffort: "minimal"}
	body := []byte(`{"model":"gpt-6.2-sol","reasoning":{"effort":"minimal"},"input":[{"type":"reasoning","id":"rs_1","encrypted_content":"gAAA=="},{"type":"message","role":"user","content":"hi"}]}`)

	resp, lazuErr := doRequestWithCompatRetry(c, info, adaptor, body, true)
	if lazuErr != nil {
		t.Fatalf("unexpected error: %v", lazuErr)
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected response: %v", resp)
	}
	defer resp.Body.Close()

	if len(adaptor.seen) != 3 {
		t.Fatalf("attempts = %d, want 3", len(adaptor.seen))
	}
	if got := gjson.Get(adaptor.seen[2], "reasoning.effort").Str; got != "low" {
		t.Fatalf("final reasoning.effort = %q, want low", got)
	}
	if got := len(gjson.Get(adaptor.seen[2], "input").Array()); got != 1 {
		t.Fatalf("final input len = %d, want 1", got)
	}
}

func TestDoRequestWithCompatRetry_DoesNotLoopOrRetryCanceled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("stops after one rewrite per feature", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

		adaptor := &stubCompatAdaptor{
			responses: []*http.Response{
				makeJSONResponse(http.StatusBadRequest, `{"error":{"message":"level \"minimal\" not supported","type":"invalid_request_error"}}`),
				makeJSONResponse(http.StatusBadRequest, `{"error":{"message":"level \"minimal\" not supported","type":"invalid_request_error"}}`),
			},
		}
		body := []byte(`{"model":"gpt-6.2-sol","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal"}`)
		resp, lazuErr := doRequestWithCompatRetry(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 106}}, adaptor, body, false)
		if resp != nil || lazuErr == nil || lazuErr.GetErrorCode() != types.ErrorCodeBadRequestBody {
			t.Fatalf("expected 400 bad_request_body, got resp=%v err=%v", resp, lazuErr)
		}
		if len(adaptor.seen) != 2 {
			t.Fatalf("attempts = %d, want 2", len(adaptor.seen))
		}
	})

	t.Run("ordinary 400 does not retry", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

		adaptor := &stubCompatAdaptor{
			responses: []*http.Response{
				makeJSONResponse(http.StatusBadRequest, `{"error":{"message":"invalid model parameter","type":"invalid_request_error"}}`),
			},
		}
		body := []byte(`{"model":"gpt-6.1-sol","input":"hi"}`)
		resp, lazuErr := doRequestWithCompatRetry(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 106}}, adaptor, body, true)
		if resp != nil || lazuErr == nil {
			t.Fatalf("expected 400 error, got resp=%v err=%v", resp, lazuErr)
		}
		if len(adaptor.seen) != 1 {
			t.Fatalf("attempts = %d, want 1", len(adaptor.seen))
		}
	})

	t.Run("canceled context does not retry", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)

		adaptor := &stubCompatAdaptor{
			responses: []*http.Response{
				makeJSONResponse(http.StatusBadRequest, `{"error":{"message":"level \"minimal\" not supported","type":"invalid_request_error"}}`),
			},
		}
		body := []byte(`{"model":"gpt-6.2-sol","reasoning_effort":"minimal"}`)
		_, lazuErr := doRequestWithCompatRetry(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 106}}, adaptor, body, false)
		if lazuErr == nil {
			t.Fatal("expected error")
		}
		if len(adaptor.seen) != 1 {
			t.Fatalf("attempts = %d, want 1", len(adaptor.seen))
		}
	})
}
