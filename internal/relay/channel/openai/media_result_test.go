package openai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/constant"
	"github.com/lazu-ai/lazu/internal/dto"
	relaycommon "github.com/lazu-ai/lazu/internal/relay/common"
	"github.com/lazu-ai/lazu/internal/types"
	"github.com/tidwall/gjson"
)

func TestImageResultsRequireDeliveredArtifacts(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"data":[]}`, 0}, {`{"error":{"message":"failure"},"data":[{"url":"https://example.org/file"}]}`, 0},
		{`{"data":[{"task_id":"pending"}]}`, 0}, {`{"data":[{"b64_json":"***"}]}`, 0},
		{`{"data":[{"url":"  "},{"url":"file:///x"}]}`, 0},
		{`{"data":[{"url":"https://example.org/a"},{"error":{"code":"blocked"}},{"b64_json":"aW1hZ2U="}]}`, 1},
		{`{"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAIAAACQkWg2AAAACXBIWXMAAAABAAAAAQBPJcTWAAAAFElEQVR4nGNkIBGwjGoY1TB8NQAAYgAAPn161xsAAAAASUVORK5CYII="},{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAIAAACQkWg2AAAA"},{"url":"https://example.org/b"}]}`, 2},
		{`{"data":[{"url":"https://name@example.org/a"}]}`, 0},
		{`{"data":[{"b64_json":"aW1hZ2U="}]}`, 0},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/images/generations", nil)
		info := &relaycommon.RelayInfo{Request: &dto.ImageRequest{Model: "test-image", N: 4}, ChannelMeta: &relaycommon.ChannelMeta{}}
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
		u, e := OpenaiHandlerWithUsage(c, info, resp)
		if tc.want == 0 {
			if e == nil || !types.IsSkipRetryError(e) || u != nil || c.Writer.Written() {
				t.Errorf("unusable result %s: err=%v usage=%v committed=%v", tc.body, e, u, c.Writer.Written())
			}
		} else if e != nil || u == nil || u.GeneratedImages == nil || *u.GeneratedImages != tc.want || !c.Writer.Written() || int(gjson.Get(w.Body.String(), "data.#").Int()) != tc.want {
			t.Errorf("partial result: err=%v usage=%v", e, u)
		}
	}
}

type truncatedAudio struct{ sent bool }

func (r *truncatedAudio) Read(buf []byte) (int, error) {
	if r.sent {
		return 0, io.ErrUnexpectedEOF
	}
	r.sent = true
	return copy(buf, "mp3"), nil
}

func TestAudioReadFailureAfterCommitIsRecorded(t *testing.T) {
	for _, n := range []int64{100, -1} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/audio/speech", nil)
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/mpeg"}}, ContentLength: n, Body: io.NopCloser(&truncatedAudio{})}
		if n > 0 {
			resp.Header.Set("Content-Length", "100")
		}
		u, _ := OpenaiTTSHandler(c, resp, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
		if u == nil || w.Body.String() != "mp3" || common.GetContextKeyString(c, constant.ContextKeyRequestErrorCode) != string(types.ErrorCodeReadResponseBodyFailed) {
			t.Errorf("length %d: missing interrupted audio evidence: body %q", n, w.Body.String())
		}
	}
}

func TestImageResultsRejectExcessAndVerifyInlineSize(t *testing.T) {
	const input = `{"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAIAAACQkWg2AAAACXBIWXMAAAABAAAAAQBPJcTWAAAAFElEQVR4nGNkIBGwjGoY1TB8NQAAYgAAPn161xsAAAAASUVORK5CYII=","size":"4096x4096"},{"url":"https://example.org/b"}]}`
	if _, count := validatedImageReply(t.Context(), []byte(input), &dto.ImageRequest{N: 1}); count != 0 {
		t.Fatal("unrequested outputs accepted")
	}
	raw, count := validatedImageReply(t.Context(), []byte(input), &dto.ImageRequest{Model: "seedream-5.0-lite", SequentialImageGeneration: "auto", SequentialImageGenerationOptions: &dto.SequentialImageOptions{MaxImages: 2}})
	if count != 2 || gjson.GetBytes(raw, "data.0.size").String() != "16x16" {
		t.Fatalf("incorrect dimensions %s", raw)
	}
}
