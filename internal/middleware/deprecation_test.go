package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestDeprecatedSetsHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	since := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	sunset := time.Date(2027, 3, 6, 0, 0, 0, 0, time.UTC)
	r := gin.New()
	r.GET("/old", Deprecated(since, sunset, "/new"), func(c *gin.Context) { c.Status(http.StatusOK) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/old", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if got := w.Header().Get("Deprecation"); got != "@1796515200" {
		t.Fatalf("Deprecation = %q", got)
	}
	if got := w.Header().Get("Sunset"); got != "Sat, 06 Mar 2027 00:00:00 GMT" {
		t.Fatalf("Sunset = %q", got)
	}
	if got := w.Header().Get("Link"); got != `</new>; rel="successor-version"` {
		t.Fatalf("Link = %q", got)
	}
}
