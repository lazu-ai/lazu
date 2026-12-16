package video

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lazu-ai/lazu/internal/dto"
)

func TestSelectPicksFamilyFromChannelAndModel(t *testing.T) {
	cases := []struct {
		name   string
		ch     Channel
		models []string
		want   string
	}{
		{"openai type defaults to gateway", Channel{Type: channelTypeOpenAI}, []string{"veo-3.1"}, dto.VideoFamilyGateway},
		{"seedance on an ark base url is ark", Channel{Type: channelTypeOpenAI, BaseURL: "https://ark.cn-beijing.volces.com/api/v3"}, []string{"doubao-seedance-1-5-pro-251215"}, dto.VideoFamilyArk},
		{"seedance on byteplus is ark", Channel{Type: channelTypeOpenAI, BaseURL: "https://ark.ap-southeast.bytepluses.com/api/v3"}, []string{"seedance-1-0-pro"}, dto.VideoFamilyArk},
		{"mapped upstream name decides too", Channel{Type: channelTypeOpenAI, BaseURL: "https://ark.cn-beijing.volces.com/api/v3"}, []string{"video-pro", "dreamina-seedance-2-0-260128"}, dto.VideoFamilyArk},
		{"seedance through an aggregator keeps the gateway", Channel{Type: channelTypeOpenAI, BaseURL: "https://openrouter.ai/api"}, []string{"doubao-seedance-1-0-pro"}, dto.VideoFamilyGateway},
		{"seedance on a custom channel keeps the envelope", Channel{Type: channelTypeCustom, BaseURL: "https://agg.example/videos"}, []string{"doubao-seedance-1-0-pro"}, dto.VideoFamilyEnvelope},
		{"an ark base url without a scheme is ark", Channel{Type: channelTypeOpenAI, BaseURL: "ark.cn-beijing.volces.com/api/v3"}, []string{"seedance-1-0-pro"}, dto.VideoFamilyArk},
		{"a lookalike host is not ark", Channel{Type: channelTypeOpenAI, BaseURL: "https://notvolces.com/api/v3"}, []string{"seedance-1-0-pro"}, dto.VideoFamilyGateway},
		{"explicit ark on a proxy host", Channel{Type: channelTypeOpenAI, BaseURL: "https://ark-proxy.internal", Settings: dto.ChannelOtherSettings{VideoFamily: dto.VideoFamilyArk}}, []string{"seedance-1-0-pro"}, dto.VideoFamilyArk},
		{"gemini type is veo", Channel{Type: channelTypeGemini}, []string{"veo-3.1"}, dto.VideoFamilyGemini},
		{"custom type is envelope", Channel{Type: channelTypeCustom}, []string{"any"}, dto.VideoFamilyEnvelope},
		{"explicit family wins", Channel{Type: channelTypeOpenAI, Settings: dto.ChannelOtherSettings{VideoFamily: dto.VideoFamilyEnvelope}}, []string{"seedance-2.0"}, dto.VideoFamilyEnvelope},
		{"envelope config implies envelope", Channel{Type: channelTypeOpenAI, Settings: dto.ChannelOtherSettings{VideoEnvelope: &dto.VideoEnvelopeConfig{Preset: "tasks"}}}, []string{"veo3.1"}, dto.VideoFamilyEnvelope},
	}
	for _, tc := range cases {
		driver, err := Select(tc.ch, tc.models...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if driver.Family() != tc.want {
			t.Fatalf("%s: family=%s want %s", tc.name, driver.Family(), tc.want)
		}
	}
	if _, err := Select(Channel{Settings: dto.ChannelOtherSettings{VideoFamily: "kling"}}, "x"); err == nil {
		t.Fatal("unknown family must be refused")
	}
}

func TestVideoStatusChecksJobAndWaitsForFinalArtifact(t *testing.T) {
	ch := Channel{Settings: dto.ChannelOtherSettings{VideoStatusURLTemplate: "/jobs/{id}"}}
	for _, tc := range []struct {
		driver Driver
		body   string
	}{
		{gatewayDriver{}, `{"id":"other","status":"completed","url":"bad"}`},
		{arkDriver{}, `{"id":"other","status":"failed"}`},
		{geminiDriver{}, `{"name":"other","done":true}`},
		{envelopeDriver{}, `{"id":"other","status":"failed"}`},
		{gatewayDriver{}, `{"id":"job","status":"completed"} {"status":"failed"}`},
	} {
		if r, err := tc.driver.ParseStatus(ch, Job{UpstreamID: "job"}, []byte(tc.body)); err == nil || r != nil {
			t.Errorf("%s accepted ambiguous poll %s: %+v", tc.driver.Family(), tc.body, r)
		}
	}
	for _, driver := range []Driver{gatewayDriver{}, envelopeDriver{}} {
		for _, status := range []string{"in_progress", "processing", "running", "unknown"} {
			r, err := driver.ParseStatus(ch, Job{UpstreamID: "job"}, []byte(`{"id":"job","status":"`+status+`","url":"preview.mp4"}`))
			if err != nil || r.State != StateRunning || r.ArtifactURL != "" || r.Facts != nil {
				t.Errorf("%s published a preview for %s: %+v, %v", driver.Family(), status, r, err)
			}
		}
		for _, raw := range []string{`{"id":"job","status":"completed","url":"clip.mp4"}`, `{"url":"clip.mp4"}`} {
			r, err := driver.ParseStatus(ch, Job{UpstreamID: "job"}, []byte(raw))
			if err != nil || r.State != StateSucceeded || r.ArtifactURL != "clip.mp4" {
				t.Errorf("final %v %v", r, err)
			}
		}
	}
}

func TestGatewayLifecycle(t *testing.T) {
	ch := Channel{Type: channelTypeOpenAI, BaseURL: "https://gateway.ai.cloudflare.com/account/gateway/openai", Key: "secret", HeaderOverride: map[string]any{"X-Extra": "v {api_key}"}}
	driver := gatewayDriver{}
	seed := int64(42)
	submit, err := driver.BuildSubmit(ch, dto.VideoRequest{Model: "veo-3.1", Prompt: "waves", Seconds: 4, Size: "1280x720", Seed: &seed,
		FrameImages: []dto.VideoFrameImage{{URL: "https://x/first.png", FrameType: "first_frame"}}}, "veo-3.1")
	if err != nil {
		t.Fatalf("BuildSubmit: %v", err)
	}
	if submit.URL != "https://gateway.ai.cloudflare.com/account/gateway/openai/videos" {
		t.Fatalf("cloudflare gateway submit url: %s", submit.URL)
	}
	if submit.Headers.Get("Authorization") != "Bearer secret" || submit.Headers.Get("X-Extra") != "v secret" {
		t.Fatalf("headers: %+v", submit.Headers)
	}
	var body map[string]any
	if err := json.Unmarshal(submit.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body["seconds"] != float64(4) || body["seed"] != float64(42) || body["frame_images"] == nil {
		t.Fatalf("body: %+v", body)
	}
	receipt, err := driver.ParseSubmit(ch, []byte(`{"id":"video_1","status":"queued"}`))
	if err != nil || receipt.UpstreamID != "video_1" {
		t.Fatalf("ParseSubmit: %+v %v", receipt, err)
	}
	if _, err := driver.ParseSubmit(ch, []byte(`{"status":"queued"}`)); err == nil {
		t.Fatal("missing id must fail")
	}
	status, err := driver.BuildStatus(ch, Job{UpstreamID: "video/42"})
	if err != nil || status.URL != "https://gateway.ai.cloudflare.com/account/gateway/openai/videos/video%2F42" {
		t.Fatalf("status url: %+v %v", status, err)
	}
	pending, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"in_progress"}`))
	if pending.State != StateRunning {
		t.Fatalf("pending: %+v", pending)
	}
	done, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"completed","video":{"url":"https://cdn.example.com/v.mp4"},"seconds":"8","usage":{"cost":0.42}}`))
	if done.State != StateSucceeded || done.ArtifactURL != "https://cdn.example.com/v.mp4" || done.Facts == nil || done.Facts.Seconds != 8 || done.Facts.ProviderCostUSD == nil || !done.Facts.Reported {
		t.Fatalf("completed: %+v facts=%+v", done, done.Facts)
	}
	failed, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"failed","error":{"code":"moderation_blocked","message":"blocked"}}`))
	if failed.State != StateFailed || failed.ErrorCode != "moderation_blocked" {
		t.Fatalf("failed: %+v", failed)
	}
	download, err := driver.BuildDownload(ch, Job{UpstreamID: "video/42"}, "")
	if err != nil || !download.Authenticated || download.URL != "https://gateway.ai.cloudflare.com/account/gateway/openai/videos/video%2F42/content" {
		t.Fatalf("content download: %+v %v", download, err)
	}
	external, err := driver.BuildDownload(Channel{Type: channelTypeOpenAI, BaseURL: "https://api.example.com", Key: "k"}, Job{UpstreamID: "job-1"}, "https://cdn.example.net/video.mp4")
	if err != nil || external.Authenticated || external.Headers.Get("Authorization") != "" {
		t.Fatalf("external artifact must not carry the key: %+v %v", external, err)
	}
	internal, err := driver.BuildDownload(Channel{Type: channelTypeOpenAI, BaseURL: "https://api.example.com", Key: "k"}, Job{UpstreamID: "job-1"}, "/artifacts/video.mp4")
	if err != nil || !internal.Authenticated || internal.URL != "https://api.example.com/artifacts/video.mp4" {
		t.Fatalf("same-origin artifact keeps the key: %+v %v", internal, err)
	}
	facts := driver.EstimateFacts([]byte(`{"seconds":7,"quality":"hd","size":"1280x720"}`), nil)
	if facts.Seconds != 7 || facts.Resolution != "720p" || facts.Ratio != "16:9" {
		t.Fatalf("estimate: %+v", facts)
	}
}

func TestArkLifecycle(t *testing.T) {
	ch := Channel{Type: channelTypeOpenAI, BaseURL: "https://gateway.example/ark/api/v3", Key: "ark-key"}
	driver := arkDriver{}
	audio := true
	submit, err := driver.BuildSubmit(ch, dto.VideoRequest{
		Model: "doubao-seedance-1-5-pro-251215", Prompt: "a fox", Seconds: 5, AspectRatio: "16:9", Resolution: "720p", GenerateAudio: &audio,
		FrameImages: []dto.VideoFrameImage{{URL: "https://x/a.png", FrameType: "first_frame"}, {URL: "https://x/b.png", FrameType: "last_frame"}},
		InputRefs:   []dto.VideoInputReference{{URL: "https://x/ref.mp4", Type: "video"}},
	}, "doubao-seedance-1-5-pro-251215")
	if err != nil {
		t.Fatalf("BuildSubmit: %v", err)
	}
	if submit.URL != "https://gateway.example/ark/api/v3/contents/generations/tasks" {
		t.Fatalf("submit url: %s", submit.URL)
	}
	var body struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Role string `json:"role"`
		} `json:"content"`
		Ratio         string `json:"ratio"`
		Duration      int    `json:"duration"`
		Resolution    string `json:"resolution"`
		GenerateAudio bool   `json:"generate_audio"`
	}
	if err := json.Unmarshal(submit.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Duration != 5 || body.Ratio != "16:9" || body.Resolution != "720p" || !body.GenerateAudio || len(body.Content) != 4 ||
		body.Content[1].Role != "first_frame" || body.Content[2].Role != "last_frame" || body.Content[3].Type != "video_url" {
		t.Fatalf("ark body: %+v", body)
	}
	receipt, err := driver.ParseSubmit(ch, []byte(`{"id":"cgt-2026-abc"}`))
	if err != nil || receipt.UpstreamID != "cgt-2026-abc" {
		t.Fatalf("ParseSubmit: %+v %v", receipt, err)
	}
	status, err := driver.BuildStatus(ch, Job{UpstreamID: "cgt-2026-abc"})
	if err != nil || status.URL != "https://gateway.example/ark/api/v3/contents/generations/tasks/cgt-2026-abc" || status.Headers.Get("Authorization") != "Bearer ark-key" {
		t.Fatalf("status: %+v %v", status, err)
	}
	done, err := driver.ParseStatus(ch, Job{}, []byte(`{"id":"cgt","status":"succeeded","content":{"video_url":"https://ark-content.tos.volces.com/x.mp4"},"usage":{"completion_tokens":108900,"total_tokens":108900},"resolution":"720p","ratio":"16:9","duration":5,"framespersecond":24,"generate_audio":true}`))
	if err != nil || done.State != StateSucceeded || done.ArtifactURL == "" || done.Facts == nil ||
		done.Facts.OutputTokens != 108900 || done.Facts.Seconds != 5 || done.Facts.Resolution != "720p" || done.Facts.FPS != 24 || !done.Facts.Audio || !done.Facts.Reported {
		t.Fatalf("succeeded: %+v facts=%+v err=%v", done, done.Facts, err)
	}
	running, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"running"}`))
	queued, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"queued"}`))
	if running.State != StateRunning || queued.State != StateQueued {
		t.Fatalf("states: %+v %+v", running, queued)
	}
	failed, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"failed","error":{"code":"SensitiveContent","message":"nope"}}`))
	if failed.State != StateFailed || failed.ErrorCode != "SensitiveContent" {
		t.Fatalf("failed: %+v", failed)
	}
	download, err := driver.BuildDownload(ch, Job{UpstreamID: "cgt"}, "https://ark-content.tos.volces.com/x.mp4")
	if err != nil || download.Authenticated {
		t.Fatalf("TOS artifact must not carry the key: %+v %v", download, err)
	}
	facts := driver.EstimateFacts(submit.Body, DefaultCapabilities("doubao-seedance-1-5-pro-251215"))
	if facts.OutputTokens != 1280*720*24*5/1024 || facts.Seconds != 5 || !facts.Audio {
		t.Fatalf("estimate: %+v", facts)
	}
	if got := ArkVideoTokens("720p", "16:9", 24, 5); got != 108000 {
		t.Fatalf("token estimate for the documented example should be about 108,900, got %d", got)
	}
}

func TestGeminiStatusURLGuardsOrigin(t *testing.T) {
	ch := Channel{Type: channelTypeGemini, BaseURL: "https://generativelanguage.googleapis.com", Key: "g"}
	driver := geminiDriver{}
	if _, err := driver.BuildStatus(ch, Job{UpstreamID: "https://attacker.example/operations/42"}); err == nil || !errors.Is(err, ErrConfiguration) {
		t.Fatalf("external operation url must be refused as configuration: %v", err)
	}
	status, err := driver.BuildStatus(ch, Job{UpstreamID: "models/veo-3/operations/op-1"})
	if err != nil || status.URL != "https://generativelanguage.googleapis.com/v1beta/models/veo-3/operations/op-1" || status.Headers.Get("x-goog-api-key") != "g" {
		t.Fatalf("status: %+v %v", status, err)
	}
	done, _ := driver.ParseStatus(ch, Job{}, []byte(`{"done":true,"response":{"generateVideoResponse":{"generatedSamples":[{"video":{"uri":"https://example.com/video.mp4"}}]}}}`))
	if done.State != StateSucceeded || done.ArtifactURL != "https://example.com/video.mp4" {
		t.Fatalf("done: %+v", done)
	}
	pending, _ := driver.ParseStatus(ch, Job{}, []byte(`{"done":false}`))
	if pending.State != StateRunning {
		t.Fatalf("pending: %+v", pending)
	}
	submit, err := driver.BuildSubmit(ch, dto.VideoRequest{Prompt: "p", Seconds: 8, Size: "720x1280", Quality: "1080p"}, "veo-3.1-generate-preview")
	if err != nil || !strings.HasSuffix(submit.URL, "/models/veo-3.1-generate-preview:predictLongRunning") {
		t.Fatalf("submit: %+v %v", submit, err)
	}
	if !strings.Contains(string(submit.Body), `"aspectRatio":"9:16"`) || !strings.Contains(string(submit.Body), `"resolution":"1080p"`) {
		t.Fatalf("gemini body: %s", submit.Body)
	}
}

func TestEnvelopeLegacyCustomTemplates(t *testing.T) {
	ch := Channel{Type: channelTypeCustom, BaseURL: "https://video.example.com/generate", Key: "k",
		Settings: dto.ChannelOtherSettings{VideoStatusURLTemplate: "/jobs/{id}"}}
	driver := envelopeDriver{}
	submit, err := driver.BuildSubmit(ch, dto.VideoRequest{Prompt: "p", Seconds: 5}, "custom-video")
	if err != nil || submit.URL != "https://video.example.com/generate" {
		t.Fatalf("legacy custom submit goes to the base url verbatim: %+v %v", submit, err)
	}
	status, err := driver.BuildStatus(ch, Job{UpstreamID: "job/42"})
	if err != nil || status.URL != "https://video.example.com/jobs/job%2F42" {
		t.Fatalf("status: %+v %v", status, err)
	}
	if _, err := driver.BuildStatus(Channel{Type: channelTypeCustom, BaseURL: "https://video.example.com/generate"}, Job{UpstreamID: "job"}); !errors.Is(err, ErrConfiguration) {
		t.Fatalf("missing template must be a configuration error: %v", err)
	}
	if _, err := driver.BuildDownload(ch, Job{UpstreamID: "job"}, ""); !errors.Is(err, ErrConfiguration) {
		t.Fatalf("missing content template must be a configuration error: %v", err)
	}
	withContent := ch
	withContent.Settings.VideoContentURLTemplate = "/jobs/{id}/content"
	download, err := driver.BuildDownload(withContent, Job{UpstreamID: "job"}, "")
	if err != nil || !download.Authenticated || download.URL != "https://video.example.com/jobs/job/content" {
		t.Fatalf("content template: %+v %v", download, err)
	}
	relative, err := driver.BuildDownload(Channel{Type: channelTypeCustom, BaseURL: "https://video.example.com/api/v1"}, Job{}, "jobs/123")
	if err != nil || relative.URL != "https://video.example.com/api/v1/jobs/123" {
		t.Fatalf("relative artifact keeps the base path: %+v %v", relative, err)
	}
}

func TestEnvelopeTasksPreset(t *testing.T) {
	ch := Channel{Type: channelTypeOpenAI, BaseURL: "https://aggregator.example", Key: "agg",
		Settings: dto.ChannelOtherSettings{VideoEnvelope: &dto.VideoEnvelopeConfig{Preset: "tasks"}}}
	driver, err := Select(ch, "seedance-2.0")
	if err != nil || driver.Family() != dto.VideoFamilyEnvelope {
		t.Fatalf("select: %v %v", driver, err)
	}
	submit, err := driver.BuildSubmit(ch, dto.VideoRequest{Prompt: "kitten", Seconds: 5, Resolution: "720p", AspectRatio: "16:9",
		FrameImages: []dto.VideoFrameImage{{URL: "https://x/first.png", FrameType: "first_frame"}}}, "seedance-2.0")
	if err != nil || submit.URL != "https://aggregator.example/v1/videos/generations" {
		t.Fatalf("submit: %+v %v", submit, err)
	}
	if !strings.Contains(string(submit.Body), `"duration":5`) || !strings.Contains(string(submit.Body), `"size":"16:9"`) || !strings.Contains(string(submit.Body), `"image_with_roles"`) {
		t.Fatalf("tasks body: %s", submit.Body)
	}
	receipt, err := driver.ParseSubmit(ch, []byte(`{"code":200,"data":[{"status":"submitted","task_id":"task_01KM"}]}`))
	if err != nil || receipt.UpstreamID != "task_01KM" {
		t.Fatalf("array task id: %+v %v", receipt, err)
	}
	status, err := driver.BuildStatus(ch, Job{UpstreamID: "task_01KM"})
	if err != nil || status.URL != "https://aggregator.example/v1/tasks/task_01KM" {
		t.Fatalf("status url: %+v %v", status, err)
	}
	processing, _ := driver.ParseStatus(ch, Job{}, []byte(`{"code":200,"data":{"status":"processing","progress":40}}`))
	if processing.State != StateRunning {
		t.Fatalf("processing: %+v", processing)
	}
	done, _ := driver.ParseStatus(ch, Job{}, []byte(`{"code":200,"data":{"status":"completed","cost":0.15,"result":{"videos":[{"url":["https://cdn.aggregator.example/v.mp4"]}]}}}`))
	if done.State != StateSucceeded || done.ArtifactURL != "https://cdn.aggregator.example/v.mp4" || done.Facts == nil || done.Facts.ProviderCostUSD == nil || *done.Facts.ProviderCostUSD != 0.15 || !done.Facts.Reported {
		t.Fatalf("completed: %+v facts=%+v", done, done.Facts)
	}
	failed, _ := driver.ParseStatus(ch, Job{}, []byte(`{"code":200,"data":{"status":"failed","error":{"code":1001,"message":"nsfw"}}}`))
	if failed.State != StateFailed || failed.ErrorCode != "1001" || failed.ErrorMessage != "nsfw" {
		t.Fatalf("failed: %+v", failed)
	}
	cancelled, _ := driver.ParseStatus(ch, Job{}, []byte(`{"code":200,"data":{"status":"cancelled"}}`))
	if cancelled.State != StateCancelled {
		t.Fatalf("cancelled: %+v", cancelled)
	}
	download, err := driver.BuildDownload(ch, Job{UpstreamID: "task_01KM"}, "https://cdn.aggregator.example/v.mp4")
	if err != nil || download.Authenticated {
		t.Fatalf("cdn artifact must not carry the key: %+v %v", download, err)
	}
}

func TestCapabilitiesValidate(t *testing.T) {
	caps := DefaultCapabilities("doubao-seedance-1-0-pro-250528")
	if err := caps.Validate(&dto.VideoRequest{Seconds: 5, Size: "1280x720"}); err != nil {
		t.Fatalf("valid request refused: %v", err)
	}
	err := caps.Validate(&dto.VideoRequest{Seconds: 7})
	if err == nil || err.Field != "seconds" || len(err.Allowed) != 2 {
		t.Fatalf("duration outside the list: %v", err)
	}
	err = caps.Validate(&dto.VideoRequest{Seconds: 5, Resolution: "4k"})
	if err == nil || err.Field != "resolution" {
		t.Fatalf("resolution outside the list: %v", err)
	}
	err = caps.Validate(&dto.VideoRequest{Seconds: 5, InputRefs: []dto.VideoInputReference{{URL: "x", Type: "video"}}})
	if err == nil || err.Field != "input" {
		t.Fatalf("reference video unsupported on 1.0: %v", err)
	}
	err = caps.Validate(&dto.VideoRequest{Seconds: 5, Extra: map[string]json.RawMessage{"foo": json.RawMessage(`1`)}})
	if err == nil || err.Field != "foo" {
		t.Fatalf("passthrough outside the allowlist: %v", err)
	}
	if err := caps.Validate(&dto.VideoRequest{Seconds: 5, Extra: map[string]json.RawMessage{"_lazu_media_job_id": json.RawMessage(`"mjob"`), "final_group": json.RawMessage(`"agent"`), "watermark": json.RawMessage(`false`)}}); err != nil {
		t.Fatalf("the gateway's own fields never fail the passthrough allowlist: %v", err)
	}
	if err := (&dto.VideoCapabilities{}).Validate(&dto.VideoRequest{Seconds: 99, Extra: map[string]json.RawMessage{"seed": json.RawMessage(`42`)}}); err != nil {
		t.Fatalf("empty row constrains nothing: %v", err)
	}
	if DefaultCapabilities("unknown-video").IsEmpty() != true {
		t.Fatal("unknown model gets an empty row")
	}
}

func TestLookupWalksArrays(t *testing.T) {
	payload, _ := decodeObject([]byte(`{"data":[{"task_id":12345}],"nested":{"list":["a","b"]}}`))
	if got := firstString(payload, "data.0.task_id"); got != "12345" {
		t.Fatalf("numeric id rendered: %q", got)
	}
	if got := firstString(payload, "nested.list.1"); got != "b" {
		t.Fatalf("array index: %q", got)
	}
	if got := firstString(payload, "data.3.task_id", "missing"); got != "" {
		t.Fatalf("out of range: %q", got)
	}
}

func TestReviewFixes(t *testing.T) {
	// Terminal length and tier are the provider's own report.
	done, _ := gatewayDriver{}.ParseStatus(Channel{}, Job{}, []byte(`{"status":"completed","url":"https://cdn.example.com/v.mp4","seconds":6,"resolution":"720p"}`))
	if done.Facts == nil || done.Facts.Seconds != 6 || !done.Facts.Reported {
		t.Fatalf("gateway duration should count as reported: %+v", done.Facts)
	}
	ch := Channel{Type: channelTypeCustom, BaseURL: "https://video.example.com/x", Settings: dto.ChannelOtherSettings{VideoStatusURLTemplate: "/jobs/{id}"}}
	env, _ := envelopeDriver{}.ParseStatus(ch, Job{}, []byte(`{"status":"completed","url":"https://cdn.example.com/v.mp4","seconds":4}`))
	if env.Facts == nil || env.Facts.Seconds != 4 || !env.Facts.Reported {
		t.Fatalf("envelope duration should count as reported: %+v", env.Facts)
	}
	// Veo refuses a frame it cannot take instead of dropping it.
	gemini := Channel{Type: channelTypeGemini, BaseURL: "https://generativelanguage.googleapis.com", Key: "g"}
	_, err := geminiDriver{}.BuildSubmit(gemini, dto.VideoRequest{Prompt: "p", FrameImages: []dto.VideoFrameImage{{URL: "https://x/a.png", FrameType: "first_frame"}}}, "veo-3.1")
	if !errors.Is(err, ErrUnsupportedInput) {
		t.Fatalf("an https frame must be refused for Veo: %v", err)
	}
	if _, err := (geminiDriver{}).BuildSubmit(gemini, dto.VideoRequest{Prompt: "p", FrameImages: []dto.VideoFrameImage{{URL: "gs://bucket/a.png", FrameType: "first_frame"}}}, "veo-3.1"); err != nil {
		t.Fatalf("a gs:// frame is accepted: %v", err)
	}
	// {model} in a Custom base URL is the upstream model.
	custom := Channel{Type: channelTypeCustom, BaseURL: "https://video.example.com/generate/{model}", Settings: dto.ChannelOtherSettings{VideoStatusURLTemplate: "/jobs/{id}"}}
	submit, err := envelopeDriver{}.BuildSubmit(custom, dto.VideoRequest{Prompt: "p"}, "wan-3")
	if err != nil || submit.URL != "https://video.example.com/generate/wan-3" {
		t.Fatalf("model placeholder: %+v %v", submit, err)
	}
	// Jobs from before pinning keep their channel-type family.
	if LegacyFamily(channelTypeOpenAI) != dto.VideoFamilyGateway || LegacyFamily(channelTypeGemini) != dto.VideoFamilyGemini || LegacyFamily(channelTypeCustom) != dto.VideoFamilyEnvelope {
		t.Fatal("legacy families")
	}
	// Default-only rows are rows.
	if (&dto.VideoCapabilities{DefaultSeconds: 6}).IsEmpty() {
		t.Fatal("a row with only defaults must be kept")
	}
	// Unknown resolutions and frame types are refused.
	caps := DefaultCapabilities("veo-3.1")
	if err := caps.Validate(&dto.VideoRequest{Seconds: 8, Resolution: "900p"}); err == nil || err.Field != "resolution" {
		t.Fatalf("an unreadable resolution must be refused: %v", err)
	}
	for _, frameType := range []string{"", "first", "lastframe"} {
		req := dto.VideoRequest{FrameImages: []dto.VideoFrameImage{{URL: "gs://b/a.png", FrameType: frameType}}}
		if err := req.ValidateInputs(); err == nil || err.Field != "frame_images.frame_type" {
			t.Fatalf("frame_type %q must be refused: %v", frameType, err)
		}
	}
	bad := dto.VideoRequest{InputRefs: []dto.VideoInputReference{{URL: "https://x/a.mp4", Type: "clip"}}}
	if err := bad.ValidateInputs(); err == nil || err.Field != "input_references.type" {
		t.Fatalf("an unknown reference type must be refused: %v", err)
	}
	good := dto.VideoRequest{FrameImages: []dto.VideoFrameImage{{URL: "gs://b/a.png", FrameType: "last_frame"}}, InputRefs: []dto.VideoInputReference{{URL: "https://x/a.png"}}}
	if err := good.ValidateInputs(); err != nil {
		t.Fatalf("valid inputs refused: %v", err)
	}
}

func TestEnvelopeLegacyCustomReadsDataStatus(t *testing.T) {
	ch := Channel{Type: channelTypeCustom, BaseURL: "https://video.example.com/generate", Key: "k",
		Settings: dto.ChannelOtherSettings{VideoStatusURLTemplate: "/jobs/{id}", VideoContentURLTemplate: "/jobs/{id}/content"}}
	driver := envelopeDriver{}
	failed, err := driver.ParseStatus(ch, Job{}, []byte(`{"data":{"status":"failed"}}`))
	if err != nil || failed.State != StateFailed {
		t.Fatalf("data.status failed must fail the job: %+v %v", failed, err)
	}
	done, err := driver.ParseStatus(ch, Job{}, []byte(`{"data":{"status":"completed"}}`))
	if err != nil || done.State != StateSucceeded {
		t.Fatalf("data.status completed must succeed (the clip comes from the content template): %+v %v", done, err)
	}
	top, _ := driver.ParseStatus(ch, Job{}, []byte(`{"status":"queued","data":{"status":"completed"}}`))
	if top.State != StateQueued {
		t.Fatalf("a top-level status still wins: %+v", top)
	}
}

func TestArkResultWithoutBillingFactsHasNoFacts(t *testing.T) {
	ch := Channel{Type: channelTypeOpenAI, BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Key: "k"}
	done, err := arkDriver{}.ParseStatus(ch, Job{}, []byte(`{"id":"cgt","status":"succeeded","content":{"video_url":"https://ark-content.tos.volces.com/x.mp4"}}`))
	if err != nil || done.State != StateSucceeded {
		t.Fatalf("status: %+v %v", done, err)
	}
	if done.Facts != nil {
		t.Fatalf("a result without usage, duration or resolution reports nothing: %+v", done.Facts)
	}
}

func TestArkEstimateDoesNotPriceSoundAModelCannotMake(t *testing.T) {
	driver := arkDriver{}
	body := []byte(`{"model":"doubao-seedance-1-0-pro","duration":5,"resolution":"720p","ratio":"16:9"}`)
	if facts := driver.EstimateFacts(body, DefaultCapabilities("doubao-seedance-1-0-pro")); facts.Audio {
		t.Fatalf("Seedance 1.0 makes no sound; its estimate must not carry audio: %+v", facts)
	}
	if facts := driver.EstimateFacts(body, DefaultCapabilities("doubao-seedance-1-5-pro-251215")); !facts.Audio {
		t.Fatalf("Seedance 1.5 makes sound unless told not to: %+v", facts)
	}
	if facts := driver.EstimateFacts(body, nil); !facts.Audio {
		t.Fatalf("without a capability row Ark's own default (sound) holds: %+v", facts)
	}
	silent := []byte(`{"model":"doubao-seedance-1-5-pro","duration":5,"generate_audio":false}`)
	if facts := driver.EstimateFacts(silent, DefaultCapabilities("doubao-seedance-1-5-pro-251215")); facts.Audio {
		t.Fatalf("an explicit generate_audio=false wins: %+v", facts)
	}
}

func TestReferenceVideoHold(t *testing.T) {
	facts := dto.VideoFacts{Seconds: 5, Resolution: "720p", Ratio: "16:9"}
	text := dto.VideoRequest{Prompt: "p"}
	if got := WithReferenceVideoHold(facts, text, nil); got.ReferenceSeconds != 0 {
		t.Fatalf("no reference video, no hold: %+v", got)
	}
	audioOnly := dto.VideoRequest{InputRefs: []dto.VideoInputReference{{URL: "https://x/a.mp3", Type: "audio"}}}
	if got := WithReferenceVideoHold(facts, audioOnly, nil); got.ReferenceSeconds != 0 {
		t.Fatalf("reference audio is not billed by the second: %+v", got)
	}
	withVideo := dto.VideoRequest{InputRefs: []dto.VideoInputReference{{URL: "https://x/a.png", Type: "image"}, {URL: "https://x/r.mp4", Type: "video"}}}
	if got := WithReferenceVideoHold(facts, withVideo, nil); got.ReferenceSeconds != DefaultMaxReferenceVideoSeconds {
		t.Fatalf("no row limit holds the default 30 s: %+v", got)
	}
	if got := WithReferenceVideoHold(facts, withVideo, &dto.VideoCapabilities{MaxReferenceVideoSeconds: 15}); got.ReferenceSeconds != 15 {
		t.Fatalf("the row's limit is the hold: %+v", got)
	}
	ark := dto.VideoFacts{Seconds: 5, Resolution: "720p", Ratio: "16:9", FPS: 24, OutputTokens: ArkVideoTokens("720p", "16:9", 24, 5)}
	got := WithReferenceVideoHold(ark, withVideo, &dto.VideoCapabilities{MaxReferenceVideoSeconds: 15})
	if got.OutputTokens != ArkVideoTokens("720p", "16:9", 24, 20) {
		t.Fatalf("an Ark token estimate counts input plus output seconds: %+v", got)
	}
}

func TestSeedanceReferenceLimitsByVersion(t *testing.T) {
	v25 := DefaultCapabilities("seedance-2.5")
	if v25.MinSeconds != 4 || v25.MaxSeconds != 30 || v25.MaxReferenceVideoSeconds != 30 {
		t.Fatalf("Seedance 2.5 takes 4-30 s and up to 30 s of reference video: %+v", v25)
	}
	if got := DefaultCapabilities("dreamina-seedance-2-5-260628"); got.MaxReferenceVideoSeconds != 30 {
		t.Fatalf("the dated Ark name is 2.5 too: %+v", got)
	}
	if got := DefaultCapabilities("dreamina-seedance-2-0-260128"); got.MaxReferenceVideoSeconds != 15 || got.MaxSeconds != 15 {
		t.Fatalf("Seedance 2.0 takes up to 15 s of reference video: %+v", got)
	}
}

func TestAdaptiveRatioForReferences(t *testing.T) {
	caps := &dto.VideoCapabilities{Ratios: []string{"16:9", "9:16", "adaptive"}}
	withVideo := dto.VideoRequest{InputRefs: []dto.VideoInputReference{{URL: "https://x/r.mp4", Type: "video"}}}
	AdaptiveRatioForReferences(&withVideo, caps)
	if withVideo.AspectRatio != "adaptive" {
		t.Fatalf("reference video with no ratio sends adaptive: %+v", withVideo)
	}
	withFrame := dto.VideoRequest{FrameImages: []dto.VideoFrameImage{{URL: "https://x/a.png", FrameType: "first_frame"}}}
	AdaptiveRatioForReferences(&withFrame, caps)
	if withFrame.AspectRatio != "adaptive" {
		t.Fatalf("first/last frames with no ratio send adaptive: %+v", withFrame)
	}
	explicit := dto.VideoRequest{AspectRatio: "9:16", InputRefs: withVideo.InputRefs}
	AdaptiveRatioForReferences(&explicit, caps)
	if explicit.AspectRatio != "9:16" {
		t.Fatalf("an explicit ratio is kept: %+v", explicit)
	}
	sized := dto.VideoRequest{Size: "1280x720", InputRefs: withVideo.InputRefs}
	AdaptiveRatioForReferences(&sized, caps)
	if sized.AspectRatio != "" {
		t.Fatalf("an explicit size is kept: %+v", sized)
	}
	textOnly := dto.VideoRequest{Prompt: "p"}
	AdaptiveRatioForReferences(&textOnly, caps)
	if textOnly.AspectRatio != "" {
		t.Fatalf("text-to-video keeps the model default: %+v", textOnly)
	}
	noAdaptive := dto.VideoRequest{InputRefs: withVideo.InputRefs}
	AdaptiveRatioForReferences(&noAdaptive, &dto.VideoCapabilities{Ratios: []string{"16:9"}})
	if noAdaptive.AspectRatio != "" {
		t.Fatalf("a model without adaptive is left alone: %+v", noAdaptive)
	}
}

func TestGatewayCanvasPresetsPreserveTierAndNominalRatio(t *testing.T) {
	caps := &dto.VideoCapabilities{
		Resolutions: []string{"540p", "768p"},
		Ratios:      []string{"16:9", "9:16", "21:9"},
		CanvasPresets: map[string]dto.VideoCanvasPreset{
			"960x544":  {Resolution: "540p", AspectRatio: "16:9"},
			"768x1344": {Resolution: "768p", AspectRatio: "9:16"},
			"1536x672": {Resolution: "768p", AspectRatio: "21:9"},
		},
		DefaultResolution: "768p",
	}
	driver := gatewayDriver{}
	for _, tc := range []struct{ size, resolution, ratio string }{
		{"960x544", "540p", "16:9"},
		{"768x1344", "768p", "9:16"},
		{"1536x672", "768p", "7:3"},
	} {
		req := dto.VideoRequest{Prompt: "Ocean", Size: tc.size, Seconds: 5}
		if err := caps.Validate(&req); err != nil {
			t.Fatal(err)
		}
		upstream, err := driver.BuildSubmit(Channel{}, req, "video-model")
		if err != nil {
			t.Fatal(err)
		}
		estimate := driver.EstimateFacts(upstream.Body, caps)
		if estimate.Resolution != tc.resolution || estimate.Ratio != tc.ratio {
			t.Fatalf("incorrect estimate: %+v", estimate)
		}
		finished := []byte(`{"status":"completed","seconds":"5","resolution":"` + tc.resolution + `","aspect_ratio":"` + tc.ratio + `"}`)
		result, err := driver.ParseStatus(Channel{}, Job{}, finished)
		if err != nil || result.Facts == nil || result.Facts.Resolution != tc.resolution || result.Facts.Ratio != tc.ratio {
			t.Fatalf("incorrect completed result: %+v, %v", result, err)
		}
	}
	for _, req := range []dto.VideoRequest{
		{Size: "960x544", Resolution: "768p"},
		{Size: "960x544", Quality: "768p"},
		{Size: "768x1344", AspectRatio: "16:9"},
		{Size: "1024x768"},
	} {
		if err := caps.Validate(&req); err == nil {
			t.Fatalf("invalid preset was accepted: %+v", req)
		}
	}
	if err := caps.Validate(&dto.VideoRequest{Resolution: "768p"}); err != nil {
		t.Fatal(err)
	}
	if got := dto.NormalizeVideoResolution("1344x768"); got != "720p" {
		t.Fatalf("unconfigured size inference changed: %s", got)
	}
}

func TestMiniMaxH3DefaultCapabilitiesInclude2K(t *testing.T) {
	caps := DefaultCapabilities("minimax-h3")
	if caps == nil || caps.MinSeconds != 5 || caps.MaxSeconds != 15 {
		t.Fatalf("unexpected minimax-h3 duration bounds: %+v", caps)
	}
	wantRes := map[string]bool{"480p": true, "768p": true, "2k": true}
	for _, r := range caps.Resolutions {
		delete(wantRes, r)
	}
	if len(wantRes) != 0 {
		t.Fatalf("missing minimax-h3 resolutions: %v (got %v)", wantRes, caps.Resolutions)
	}
}
