package service

import (
	"testing"

	"github.com/lazu-ai/lazu/internal/common"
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
