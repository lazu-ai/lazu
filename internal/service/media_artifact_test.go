package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

func TestIsSupportedMediaArtifactMIMERejectsActiveContent(t *testing.T) {
	cases := []struct {
		kind     string
		mimeType string
		want     bool
	}{
		{kind: model.MediaJobKindImage, mimeType: "image/png", want: true},
		{kind: model.MediaJobKindImage, mimeType: "image/svg+xml", want: false},
		{kind: model.MediaJobKindImage, mimeType: "text/html", want: false},
		{kind: model.MediaJobKindVideo, mimeType: "video/mp4; charset=binary", want: true},
		{kind: model.MediaJobKindVideo, mimeType: "application/javascript", want: false},
	}
	for _, testCase := range cases {
		if got := IsSupportedMediaArtifactMIME(testCase.kind, testCase.mimeType); got != testCase.want {
			t.Fatalf("IsSupportedMediaArtifactMIME(%q, %q)=%v want=%v", testCase.kind, testCase.mimeType, got, testCase.want)
		}
	}
}

func TestMediaArtifactsUseNormalRetentionUntilGalleryApproval(t *testing.T) {
	now := int64(1_700_000_000)
	if expiresAt := mediaJobArtifactExpiresAt(model.MediaJob{Source: "test-extension"}, now); expiresAt == nil || *expiresAt <= now {
		t.Fatalf("an extension's artifact should keep normal retention, got %v", expiresAt)
	}
	if expiresAt := mediaJobArtifactExpiresAt(model.MediaJob{Source: model.MediaJobSourceAPI}, now); expiresAt == nil || *expiresAt <= now {
		t.Fatalf("api artifact should keep normal retention, got %v", expiresAt)
	}
}

func TestAPIVideosUseTheConfiguredRetention(t *testing.T) {
	original := common.AppConfig.ArtifactStorage.APIVideoTTLHours
	t.Cleanup(func() { common.AppConfig.ArtifactStorage.APIVideoTTLHours = original })
	model.RegisterMediaJobSource("retention-test-extension")
	now := int64(1_700_000_000)
	expires := func(job model.MediaJob) int64 {
		t.Helper()
		at := mediaJobArtifactExpiresAt(job, now)
		if at == nil {
			t.Fatalf("no expiry for %+v", job)
		}
		return *at
	}

	common.AppConfig.ArtifactStorage.APIVideoTTLHours = 72
	if got := expires(model.MediaJob{Kind: model.MediaJobKindVideo, Source: model.MediaJobSourceAPI}); got != now+72*3600 {
		t.Fatalf("an API video keeps 72 hours, got %d", got-now)
	}
	if got := expires(model.MediaJob{Kind: model.MediaJobKindVideo}); got != now+72*3600 {
		t.Fatalf("a video with no source is an API video, got %d", got-now)
	}
	if got := expires(model.MediaJob{Kind: model.MediaJobKindVideo, Source: "retention-test-extension"}); got != DefaultFileExpiresAt(now) {
		t.Fatalf("an extension's video (a Studio work) keeps the file default, got %d", got-now)
	}
	if got := expires(model.MediaJob{Kind: model.MediaJobKindImage, Source: model.MediaJobSourceAPI}); got != DefaultFileExpiresAt(now) {
		t.Fatalf("an API image keeps the file default, got %d", got-now)
	}

	common.AppConfig.ArtifactStorage.APIVideoTTLHours = 0
	if got := expires(model.MediaJob{Kind: model.MediaJobKindVideo, Source: model.MediaJobSourceAPI}); got != DefaultFileExpiresAt(now) {
		t.Fatalf("unset keeps the file default, got %d", got-now)
	}
}

func TestImageVerificationReadsPixels(t *testing.T) {
	for _, tc := range []struct{ mime, encoded string }{
		{"image/avif", "AAAAIGZ0eXBhdmlmAAAAAGF2aWZtaWYxbWlhZk1BMUIAAAD5bWV0YQAAAAAAAAAvaGRscgAAAAAAAAAAcGljdAAAAAAAAAAAAAAAAFBpY3R1cmVIYW5kbGVyAAAAAA5waXRtAAAAAAABAAAAHmlsb2MAAAAARAAAAQABAAAAAQAAASEAAAAWAAAAKGlpbmYAAAAAAAEAAAAaaW5mZQIAAAAAAQAAYXYwMUNvbG9yAAAAAGppcHJwAAAAS2lwY28AAAAUaXNwZQAAAAAAAAAQAAAAEAAAABBwaXhpAAAAAAMICAgAAAAMYXYxQ4EADAAAAAATY29scm5jbHgAAgACAAIAAAAAF2lwbWEAAAAAAAAAAQABBAECgwQAAAAebWRhdAoGGAz/2gCAMgwYAAAAUAAAAKmOWNQ="},
		{"image/png", "iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAIAAACQkWg2AAAACXBIWXMAAAABAAAAAQBPJcTWAAAAFElEQVR4nGNkIBGwjGoY1TB8NQAAYgAAPn161xsAAAAASUVORK5CYII="},
	} {
		data, out, err := DecodeInlineImage(t.Context(), "data:"+tc.mime+";base64,"+tc.encoded)
		if err != nil || out.Width != 16 || out.Height != 16 || out.MIME != tc.mime || len(out.SHA256) != 64 || out.Bytes != int64(len(data)) {
			t.Fatalf("valid image %s: %+v %v", tc.mime, out, err)
		}
		if _, err := VerifyImageArtifact(t.Context(), data[:len(data)/2]); err == nil {
			t.Fatalf("accepted a partial %s", tc.mime)
		}
	}
}

func TestMediaPurchaseRequiresCumulativeReceipt(t *testing.T) {
	d := &dto.Dispatch{CostState: "pending"}
	op := &model.MediaOperation{Dispatch: d}
	valid := []byte(`{"cost":{"debit":0.1,"credit":0.02}}`)
	if observeMediaPurchase(op, valid) {
		t.Fatal("unconfigured cost accepted")
	}
	op.DebitUSDPath = "cost.debit"
	op.RefundUSDPath = "cost.credit"
	for _, raw := range []string{`{}`, `{"cost":{"debit":null,"credit":0}}`, `{"cost":{"debit":"0.1","credit":0}}`, `{"cost":{"debit":0.1}}`, `{"cost":{"debit":0.1,"credit":0.2}}`, `{"cost":{"debit":0.1,"credit":-1}}`, `{"cost":{"debit":1e300,"credit":0}}`} {
		if observeMediaPurchase(op, []byte(raw)) || d.CostUSD != nil || d.CostState != "pending" {
			t.Fatalf("invalid cost %s", raw)
		}
	}
	if !observeMediaPurchase(op, valid) || d.CostUSD == nil || *d.CostUSD != .08 || observeMediaPurchase(op, valid) {
		t.Fatal("repeated cumulative receipt changed net debit")
	}
	if !observeMediaPurchase(op, []byte(`{"cost":{"debit":0.1,"credit":0.1}}`)) || *d.CostUSD != 0 || *d.RefundUSD != .1 || observeMediaPurchase(op, valid) || *d.CostUSD != 0 {
		t.Fatal("older receipt undid refund")
	}
	op.Dispatch = &dto.Dispatch{}
	op.RefundUSDPath = ""
	if !observeMediaPurchase(op, []byte(`{"cost":{"debit":0}}`)) || op.Dispatch.CostState != "reported" || op.Dispatch.DebitUSD == nil || *op.Dispatch.DebitUSD != 0 || op.Dispatch.RefundUSD != nil {
		t.Fatal("explicit zero confused with refund")
	}
	for _, fields := range [][2]string{{"", "refund"}, {"charge", "charge"}, {"charge", "@this"}, {"..debit", ""}, {"price.*", ""}, {"cost|@pretty", ""}} {
		rule := dto.MediaTaskRule{Model: "m", Endpoint: "image", DebitUSDPath: fields[0], RefundUSDPath: fields[1]}
		settings := dto.ChannelOtherSettings{MediaTasks: []dto.MediaTaskRule{rule}}
		if settings.ValidateStreamSettings() == nil {
			t.Fatalf("invalid mapping accepted %q", fields)
		}
	}
}

func TestMediaLookupNeedsSubmissionIdentity(t *testing.T) {
	job := model.MediaJob{Kind: model.MediaJobKindImage, Operation: model.JSONValue(`{"phase":"submitting","endpoint":"image","fingerprint":"fixture","status_path":"/jobs/{id}","lookup_path":"/receipts/{id}","dispatch":{"sequence":1,"cost_state":"unknown"}}`)}
	for _, raw := range []string{`{"status":"failed"}`, `{"status":"canceled"}`, `{"status":"succeeded","data":[{}]}`, `{"status":"queued"}`} {
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}
		if err := AcceptMediaResult(t.Context(), &job, resp, false); !errors.Is(err, ErrMediaReceiptUnknown) {
			t.Errorf("unbound lookup %s, error %v", raw, err)
		}
	}
	resp := &http.Response{StatusCode: 202, Body: io.NopCloser(strings.NewReader(`{"status":"processing"}`))}
	if err := AcceptMediaResult(t.Context(), &job, resp, true); !errors.Is(err, ErrMediaReceiptUnknown) {
		t.Errorf("accepted without a receipt: %v", err)
	}
	// A provider can omit the id when queried by an already bound task id.
	job.UpstreamJobID = "known"
	resp = &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"failed"}`))}
	if err := AcceptMediaResult(t.Context(), &job, resp, false); !errors.Is(err, ErrMediaGenerationFailed) {
		t.Errorf("bound terminal status: %v", err)
	}
}

func TestMediaAmbiguousStatusCannotPublishOrPrice(t *testing.T) {
	job := model.MediaJob{UpstreamJobID: "original", Kind: model.MediaJobKindImage, Operation: model.JSONValue(`{"phase":"accepted","endpoint":"image","fingerprint":"fixture","status_path":"/jobs/{id}","debit_usd_path":"cost","dispatch":{"sequence":1,"cost_state":"pending"}}`)}
	for _, raw := range []string{
		`{"id":"original","status":"pending","error":{"message":"retry later"}}`,
		`{"id":"original","status":"succeeded","error":{"message":"conflicting receipt"},"cost":2}`,
		`{"id":"original","status":"failed","artifact_url":"unavailable","cost":2}`,
		`{"id":"original","status":"unrecognized","data":[{"url":"unavailable"}],"cost":2}`,
		`{"id":"another","status":"completed","cost":2}`,
		`{"id":"original","task_id":"another","status":"completed","cost":2}`,
	} {
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}
		if err := AcceptMediaResult(t.Context(), &job, resp, false); !errors.Is(err, ErrMediaReceiptUnknown) || job.OperationInfo().Dispatch.CostUSD != nil {
			t.Fatalf("ambiguous receipt %s, error %v", raw, err)
		}
	}
}

func TestAPIOutputLifetimeLeavesUploadsAndExtensionFilesAlone(t *testing.T) {
	old := common.AppConfig.ArtifactStorage
	t.Cleanup(func() { common.AppConfig.ArtifactStorage = old })
	common.AppConfig.ArtifactStorage.APIMediaTTLHours = 24
	common.AppConfig.ArtifactStorage.APIVideoTTLHours = 72
	model.RegisterMediaJobSource("retention-test-extension")
	now := int64(1700000000)
	for _, kind := range []string{model.MediaJobKindAudio, model.MediaJobKindImage, model.MediaJobKindVideo} {
		job := model.MediaJob{Kind: kind, Source: model.MediaJobSourceAPI}
		if got := *mediaJobArtifactExpiresAt(job, now); got != now+86400 {
			t.Fatal(kind, got)
		}
		job.Source = "retention-test-extension"
		if got := *mediaJobArtifactExpiresAt(job, now); got != DefaultFileExpiresAt(now) || got != now+30*86400 {
			t.Fatal(kind, got)
		}
	}
}

func TestInlineDeliveryScope(t *testing.T) {
	ctx, release := WithInlineDelivery(t.Context())
	child := context.WithoutCancel(ctx)
	rememberInline(child, "a", []byte("bytes"))
	if TakeInlineDelivery(t.Context(), "a") != nil || TakeInlineDelivery(ctx, "b") != nil || string(TakeInlineDelivery(ctx, "a")) != "bytes" || TakeInlineDelivery(ctx, "a") != nil {
		t.Fatal("invalid delivery scope")
	}
	rememberInline(child, "b", []byte("b"))
	release()
	rememberInline(child, "c", []byte("c"))
	if TakeInlineDelivery(ctx, "b") != nil || TakeInlineDelivery(ctx, "c") != nil {
		t.Fatal("retained beyond request")
	}
}

func TestMediaNativeOutputRequiresBoundProtocolAndReceipt(t *testing.T) {
	job := model.MediaJob{Kind: model.MediaJobKindImage}
	for _, tc := range []struct{ protocol, reply string }{
		{"", `{"candidates":[{"finishReason":"SAFETY"}]}`},
		{"gemini", `{"id":"b","candidates":[{"finishReason":"SAFETY"}]}`},
		{"gemini", `{"id":"a","candidates":[],"data":[{"b64_json":"ambiguous"}]}`},
		{"imagen", `{"id":"a","predictions":[],"artifact_url":"ambiguous"}`},
	} {
		job.UpstreamJobID = "a"
		if tc.protocol == "" {
			job.UpstreamJobID = ""
		}
		job.Operation = model.JSONValue(`{"phase":"accepted","endpoint":"image","fingerprint":"fixture","status_path":"/jobs/{id}","image_protocol":"` + tc.protocol + `"}`)
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.reply))}
		if err := AcceptMediaResult(t.Context(), &job, resp, false); !errors.Is(err, ErrMediaReceiptUnknown) {
			t.Errorf("accepted ambiguous native reply: %s, %v", tc.reply, err)
		}
	}
}
