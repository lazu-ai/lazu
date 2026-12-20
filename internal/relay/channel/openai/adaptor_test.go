package openai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
	"github.com/lazu-ai/lazu/internal/protocol/textgen"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_responses"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/service"
	"github.com/lazu-ai/lazu/internal/storage"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/lazu-ai/lazu/packages/domain/providercap"
)

func TestGetRequestURLBuildsAzureResponsesRouteFromDialect(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
		version string
		want    string
	}{
		{name: "root preview", baseURL: "https://tenant.services.ai.azure.com", want: "https://tenant.services.ai.azure.com/openai/v1/responses?api-version=preview"},
		{name: "root latest", baseURL: "https://tenant.openai.azure.com", version: "latest", want: "https://tenant.openai.azure.com/openai/v1/responses?api-version=latest"},
		{name: "dated API", baseURL: "https://tenant.openai.azure.com", version: "2025-04-01-preview", want: "https://tenant.openai.azure.com/openai/responses?api-version=2025-04-01-preview"},
		{name: "normalized existing prefix", baseURL: "https://tenant.openai.azure.com/openai/v1", want: "https://tenant.openai.azure.com/openai/v1/responses?api-version=preview"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{
				RequestURLPath: "/v1/responses",
				ProtocolPlan:   &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIResponses, Dialect: providercap.DialectAzureOpenAI}},
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:          constant.ChannelTypeOpenAI,
					ChannelBaseUrl:       test.baseURL,
					ChannelOtherSettings: dto.ChannelOtherSettings{AzureResponsesVersion: test.version},
				},
			}
			got, err := (&Adaptor{}).GetRequestURL(info)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("GetRequestURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestGetRequestURLKeepsOpenAIResponsesRoute(t *testing.T) {
	info := &relaycommon.RelayInfo{
		RequestURLPath: "/v1/responses",
		ProtocolPlan:   &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIResponses, Dialect: "openai"}},
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, ChannelBaseUrl: "https://api.openai.com"},
	}
	got, err := (&Adaptor{}).GetRequestURL(info)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://api.openai.com/v1/responses" {
		t.Fatalf("GetRequestURL() = %q", got)
	}
}

func TestGetRequestURLBuildsAzureChatRouteFromDialect(t *testing.T) {
	tests := []struct {
		name       string
		baseURL    string
		version    string
		deployment string
		want       string
	}{
		{name: "root v1", baseURL: "https://tenant.services.ai.azure.com", deployment: "gpt-4o", want: "https://tenant.services.ai.azure.com/openai/v1/chat/completions"},
		{name: "normalized v1 prefix", baseURL: "https://tenant.openai.azure.com/openai/v1", version: "latest", deployment: "gpt-4o", want: "https://tenant.openai.azure.com/openai/v1/chat/completions"},
		{name: "dated deployment API", baseURL: "https://tenant.openai.azure.com", version: "2025-04-01-preview", deployment: "gpt-4o-prod", want: "https://tenant.openai.azure.com/openai/deployments/gpt-4o-prod/chat/completions?api-version=2025-04-01-preview"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{
				RequestURLPath: "/v1/chat/completions",
				ProtocolPlan:   &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIChat, Dialect: providercap.DialectAzureOpenAI}},
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:          constant.ChannelTypeOpenAI,
					ChannelBaseUrl:       test.baseURL,
					UpstreamModelName:    test.deployment,
					ChannelOtherSettings: dto.ChannelOtherSettings{AzureResponsesVersion: test.version},
				},
			}
			got, err := (&Adaptor{}).GetRequestURL(info)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("GetRequestURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestSetupRequestHeaderUsesAzureAPIKeyAndPreservesExplicitCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	info := &relaycommon.RelayInfo{
		ProtocolPlan: &textgen.RelayPlan{UpstreamProtocol: textgen.Protocol{Family: textgen.ProtocolOpenAIResponses, Dialect: providercap.DialectAzureOpenAI}},
		ChannelMeta:  &relaycommon.ChannelMeta{ApiKey: "azure-secret"},
	}

	header := http.Header{}
	if err := (&Adaptor{}).SetupRequestHeader(c, &header, info); err != nil {
		t.Fatal(err)
	}
	if header.Get("api-key") != "azure-secret" || header.Get("Authorization") != "" {
		t.Fatalf("Azure API-key credentials were not selected: %#v", header)
	}

	header = http.Header{"Authorization": []string{"Bearer entra-token"}}
	if err := (&Adaptor{}).SetupRequestHeader(c, &header, info); err != nil {
		t.Fatal(err)
	}
	if header.Get("Authorization") != "Bearer entra-token" || header.Get("api-key") != "" {
		t.Fatalf("explicit Entra bearer credentials were overwritten: %#v", header)
	}

	header = http.Header{"Api-Key": []string{"explicit-azure-key"}}
	if err := (&Adaptor{}).SetupRequestHeader(c, &header, info); err != nil {
		t.Fatal(err)
	}
	if header.Get("api-key") != "explicit-azure-key" || header.Get("Authorization") != "" {
		t.Fatalf("explicit Azure API-key credentials were overwritten: %#v", header)
	}
}

type videoTestStorage struct{ storage.ObjectStorage }

func (videoTestStorage) Get(_ context.Context, key string) (io.ReadCloser, error) {
	if key != "clip" {
		return nil, errors.New("not found")
	}
	return io.NopCloser(strings.NewReader("mp4-data")), nil
}

func TestNativeVideoStaging(t *testing.T) {
	t.Cleanup(service.SetUserFileStorageClientForTest(videoTestStorage{}))
	disable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = disable })
	const body = `{"model":"m","tools":[{"type":"video_read","execution":"server"}],"input":[{"role":"user","content":[{"type":"input_text","text":"file-local"},{"type":"input_video_reference","execution":"server","file_id":"file-local"}]}]}`
	const result = `{"status":"completed","output":[{"type":"video_read_call","call_id":"read","start_seconds":1},{"type":"video_read_call_output","call_id":"read","output":{"frames":[]}},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":135,"output_tokens":6,"total_tokens":141}}`
	for _, tc := range []struct {
		name                  string
		upload, stagingStatus int
		events                string
	}{
		{"success", 200, 0, "upload infer delete"},
		{"422 then success", 200, 0, "upload infer infer delete"},
		{"422 twice", 200, 0, "upload infer infer delete"},
		{"422 short deadline", 200, 0, "upload infer delete"},
		{"oversize", 0, 413, ""},
		{"storage failure", 0, 503, ""},
		{"busy", 503, 503, "upload"},
		{"rate limit", 429, 503, "upload"},
		{"rejected", 400, 400, "upload"},
		{"upload size", 413, 413, "upload"},
		{"bad receipt", 200, 503, "upload"},
		{"inference failure", 201, 0, "upload infer delete"},
		{"cancel", 200, 0, "upload infer delete"},
		{"deadline", 200, 0, "upload infer delete"},
		{"upload deadline", 200, 504, "upload"},
		{"unvalidated", 0, 400, ""},
		{"delete failure", 200, 0, "upload infer delete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LAZU_VIDEO_REQUEST_TIMEOUT_SECONDS", "120")
			switch tc.name {
			case "deadline", "upload deadline":
				t.Setenv("LAZU_VIDEO_REQUEST_TIMEOUT_SECONDS", "1")
			case "422 short deadline":
				t.Setenv("LAZU_VIDEO_REQUEST_TIMEOUT_SECONDS", "44")
			}
			var inferences atomic.Int32
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var mu sync.Mutex
			var events []string
			record := func(event string) { mu.Lock(); defer mu.Unlock(); events = append(events, event) }
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("X-Test") != "yes" {
					t.Error("missing channel headers")
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "POST /v1/files":
					record("upload")
					part, header, err := r.FormFile("file")
					if err != nil {
						t.Error(err)
						return
					}
					defer part.Close()
					data, err := io.ReadAll(part)
					if err != nil || string(data) != "mp4-data" || header.Header.Get("Content-Type") != "video/mp4" || r.FormValue("purpose") != "user_data" || r.ContentLength >= 0 {
						t.Error("invalid multipart upload")
					}
					if tc.name == "upload deadline" {
						// Multipart parsing can stop before the final HTTP chunk.
						// Read to EOF so net/http can observe the client disconnect.
						if _, err := io.Copy(io.Discard, r.Body); err != nil {
							t.Error(err)
							return
						}
						select {
						case <-r.Context().Done():
						case <-time.After(3 * time.Second):
							t.Error("upload was not canceled")
						}
						return
					}
					w.WriteHeader(tc.upload)
					if tc.upload >= 400 {
						io.WriteString(w, `{"error":{"code":"video_storage_full"}}`)
						return
					}
					if tc.name == "bad receipt" {
						io.WriteString(w, "{}")
						return
					}
					io.WriteString(w, `{"id":"file-staged"}`)
				case "POST /v1/responses":
					record("infer")
					data, err := io.ReadAll(r.Body)
					if err != nil || string(data) != strings.Replace(body, `"file_id":"file-local"`, `"file_id":"file-staged"`, 1) {
						t.Error("wrong inference payload")
					}
					if strings.HasPrefix(tc.name, "422") && (inferences.Add(1) == 1 || tc.name != "422 then success") {
						w.WriteHeader(http.StatusUnprocessableEntity)
						io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"invalid video read or sample limit exceeded"}}`)
						return
					}
					switch tc.name {
					case "inference failure":
						w.WriteHeader(500)
						io.WriteString(w, `{"error":{"message":"failure"}}`)
					case "cancel", "deadline":
						if tc.name == "cancel" {
							cancel()
						}
						select {
						case <-r.Context().Done():
						case <-time.After(3 * time.Second):
							t.Error("inference was not canceled")
						}
					default:
						io.WriteString(w, result)
					}
				case "DELETE /v1/files/file-staged":
					record("delete")
					if tc.name == "delete failure" {
						w.WriteHeader(500)
					}
				default:
					t.Error("unexpected upstream request")
					w.WriteHeader(404)
				}
			}))
			defer upstream.Close()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body)).WithContext(ctx)
			c.Request.Header.Set("Content-Type", "application/json")
			file := &model.File{ID: "file-local", StorageKey: "clip", Bytes: 8}
			if tc.name == "oversize" {
				file.Bytes++
			}
			if tc.name == "storage failure" {
				file.StorageKey = ""
			}
			if tc.name != "unvalidated" {
				common.SetContextKey(c, constant.ContextKeyVideoFile, file)
			}
			info := nativeResponsesInfo()
			info.Execution = &relaycommon.Execution{}
			info.ChannelId = 1
			info.ChannelSetting.MaxInFlight = 1
			info.ChannelBaseUrl = upstream.URL
			info.ApiKey = "test-key"
			info.HeadersOverride = map[string]interface{}{"X-Test": "yes"}
			info.ChannelOtherSettings.Capabilities = &dto.ChannelCapabilities{VideoMaxBytes: 8}
			req, _, err := openai_responses.Decode([]byte(body))
			if err != nil {
				t.Fatal(err)
			}
			info.ProtocolRequest = req
			features, _ := textgen.ExtractFeatures(req)
			family := textgen.Protocol{Family: textgen.ProtocolOpenAIResponses}
			info.ProtocolPlan = &textgen.RelayPlan{Native: true, Features: features, ClientProtocol: family, UpstreamProtocol: family}
			a := &Adaptor{}
			before := common.SnapshotHotPathMetrics().Counters["video.cleanup.failed"]
			resp, err := a.DoRequest(c, info, strings.NewReader(body))
			switch {
			case tc.stagingStatus != 0:
				var failure *types.LazuError
				if !errors.As(err, &failure) || failure.WireStatus() != tc.stagingStatus || !types.IsSkipRetryError(failure) || failure.GetErrorCode() != types.ErrorCodeVideoStagingFailed {
					t.Fatalf("staging error %v", err)
				}
				if eligible, failed := types.ChannelHealthVerdict(tc.stagingStatus, failure.GetErrorCode(), true); eligible || failed || service.ShouldDisableChannel(info.ChannelType, failure) || info.LastDispatch() != nil || common.GetContextKeyBool(c, constant.ContextKeyProviderAttempted) {
					t.Error("staging counted as inference failure")
				}
				if tc.stagingStatus == 504 && !strings.Contains(failure.ToOpenAIError().Message, "timed out") {
					t.Error("missing video timeout explanation")
				}
				if tc.upload == 429 || tc.upload == 503 {
					if w.Header().Get("Retry-After") == "" || !strings.Contains(failure.ToOpenAIError().Message, "busy") {
						t.Error("expected retry hint")
					}
				}
			case tc.name == "cancel" || tc.name == "deadline":
				var failure *types.LazuError
				if !errors.As(err, &failure) || tc.name == "deadline" && failure.GetErrorCode() != types.ErrorCodeUpstreamTimeout || tc.name == "cancel" && failure.GetErrorCode() != types.ErrorCodeClientCanceled {
					t.Fatalf("unexpected error: %v", err)
				}
			case err != nil:
				t.Fatal(err)
			case tc.name == "422 twice" || tc.name == "422 short deadline":
				if failure := service.RelayErrorHandler(c, resp, false); failure == nil || failure.WireStatus() != 422 {
					t.Fatalf("expected final 422, got %v", failure)
				}
			case tc.name == "inference failure":
				if service.RelayErrorHandler(c, resp, false) == nil {
					t.Error("expected inference error")
				}
			default:
				usage, failure := a.DoResponse(c, resp, info)
				if failure != nil || w.Body.String() != result || usage.PromptTokens != 135 || usage.CompletionTokens != 6 || info.CanSendAgain() || info.Aggregating {
					t.Fatalf("usage %v, failure %v, response %s", usage, failure, w.Body.String())
				}
			}
			if tc.name == "422 then success" || tc.name == "422 twice" {
				sends := info.Dispatches()
				if len(sends) != 2 || info.ConfirmedSends() != 2 || info.CanSendAgain() ||
					sends[0].HTTPStatus != 422 || sends[0].Complete || sends[0].CompleteMS == 0 || sends[0].ErrorCode == "" ||
					sends[0].HasUsage || sends[0].RetryReason != relaycommon.VideoReadRetry || sends[0].ChannelID != sends[1].ChannelID ||
					sends[1].HTTPStatus != resp.StatusCode || sends[1].Sequence != 2 || sends[1].ReplaySafe {
					t.Fatalf("unexpected video dispatches: %+v", sends)
				}
			}
			if tc.name == "delete failure" && common.SnapshotHotPathMetrics().Counters["video.cleanup.failed"] != before+1 {
				t.Error("missing cleanup counter")
			}
			mu.Lock()
			defer mu.Unlock()
			if got := strings.Join(events, " "); got != tc.events {
				t.Fatalf("got %q, want %q", got, tc.events)
			}
		})
	}
}
