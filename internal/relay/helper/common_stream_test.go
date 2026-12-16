package helper

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStringDataMultilinePreservesOneEvent(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	ClaudeFrame(c, "content_block_delta", []byte("{\r\n  \"delta\":\"ok\"\n}"))
	if err := StringData(c, "{\n\"delta\":1\n}"); err != nil {
		t.Fatal(err)
	}
	want := "event: content_block_delta\ndata: {\ndata:   \"delta\":\"ok\"\ndata: }\n\ndata: {\ndata: \"delta\":1\ndata: }\n\n"
	if rec.Body.String() != want {
		t.Fatalf("multiline frames %q", rec.Body)
	}
}

func TestStringDataWritesDataFramesAndDone(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)

	if err := StringData(c, `{"delta":"one"}`); err != nil {
		t.Fatalf("first StringData failed: %v", err)
	}
	if err := PingData(c); err != nil {
		t.Fatalf("PingData failed: %v", err)
	}
	Done(c)

	body := recorder.Body.String()
	if !strings.Contains(body, `data: {"delta":"one"}`) {
		t.Fatalf("data frame missing from stream: %q", body)
	}
	if !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("done frame missing from stream: %q", body)
	}
}
