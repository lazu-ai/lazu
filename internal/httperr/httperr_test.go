package httperr

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/types"
	"gorm.io/gorm"
)

func write(t *testing.T, err error, openAI bool) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/x", nil)
	c.Set(common.RequestIdKey, "req_test")
	if openAI {
		WriteOpenAI(c, err)
	} else {
		Write(c, err)
	}
	var body map[string]any
	if decodeErr := json.Unmarshal(w.Body.Bytes(), &body); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	return w, body
}

func errorObject(body map[string]any) map[string]any {
	object, _ := body["error"].(map[string]any)
	return object
}

func TestRawErrorsNeverReachTheClient(t *testing.T) {
	w, body := write(t, errors.New(`pq: relation "users" does not exist`), false)
	if w.Code != http.StatusInternalServerError || body["success"] != false {
		t.Fatalf("status %d body %v", w.Code, body)
	}
	e := errorObject(body)
	if e["code"] != "internal_error" || e["lazu"] != "LZ-9001" || e["request_id"] != "req_test" {
		t.Fatalf("error object %v", e)
	}
	if strings.Contains(w.Body.String(), "relation") {
		t.Fatalf("cause leaked: %s", w.Body.String())
	}
	if w.Header().Get(HeaderLazuError) != "LZ-9001" {
		t.Fatalf("missing %s header", HeaderLazuError)
	}
}

func TestCodedErrorsKeepCodeStatusAndDetails(t *testing.T) {
	w, body := write(t, types.Err(types.ErrorCodeInvalidRequest, types.D{"field": "email"}), false)
	e := errorObject(body)
	if w.Code != http.StatusBadRequest || e["code"] != "invalid_request" || e["param"] != "email" || e["type"] != "invalid_request_error" {
		t.Fatalf("status %d error %v", w.Code, e)
	}
	if details, _ := e["details"].(map[string]any); details["field"] != "email" {
		t.Fatalf("details %v", e["details"])
	}
}

func TestRecordNotFoundAndInternalRows(t *testing.T) {
	w, body := write(t, gorm.ErrRecordNotFound, false)
	if w.Code != http.StatusNotFound || errorObject(body)["code"] != "resource_not_found" {
		t.Fatalf("not found: %d %v", w.Code, body)
	}
	w, body = write(t, types.Err(types.ErrorCodeQueryDataError), true)
	e := errorObject(body)
	if w.Code != http.StatusInternalServerError || e["code"] != "internal_error" || body["success"] != nil {
		t.Fatalf("internal row through OpenAI envelope: %d %v", w.Code, body)
	}
}

func TestOperatorDetailsNeverReachEitherEnvelope(t *testing.T) {
	for _, code := range []types.ErrorCode{types.ErrorCodeUpstreamAuthFailed, types.ErrorCodeChannelInvalidKey, types.ErrorCodeUpstreamBillingFailed, types.ErrorCodeQueryDataError} {
		for _, err := range []error{
			types.Err(code, types.D{"reason": "private diagnostic", "field": "private field"}),
			types.NewError(errors.New("private cause"), code, types.ErrOptionWithDetails(types.D{"reason": "private diagnostic"})),
		} {
			for _, openAI := range []bool{true, false} {
				w, body := write(t, err, openAI)
				e := errorObject(body)
				if e["details"] != nil || e["param"] != nil || strings.Contains(w.Body.String(), "private") {
					t.Fatalf("%s: private diagnostic leaked: %s", code, w.Body)
				}
			}
		}
	}
}

func TestOperatorConsoleValidationDetailsRequireAuthenticatedRole(t *testing.T) {
	for _, tc := range []struct {
		path    string
		role    int
		visible bool
	}{
		{"/api/channel/", common.RoleRootUser, true},
		{"/api/channel/", common.RoleCommonUser, false},
		{"/api/channel/", 0, false},
		{"/v1/messages", common.RoleRootUser, false},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, tc.path, nil)
		c.Set("role", tc.role)
		// A caller-supplied role header must never grant diagnostic access.
		c.Request.Header.Set("X-Lazu-Role", "100")
		_, body := Resolve(c, types.Err(types.ErrorCodeChannelLaneInvalid, types.D{"lane": "invalid-lane"}))
		if (body.Details != nil) != tc.visible {
			t.Fatalf("path=%s role=%d details=%v", tc.path, tc.role, body.Details)
		}
		_, body = Resolve(c, types.Err(types.ErrorCodeInternalError, types.D{"reason": "private"}))
		if body.Details != nil {
			t.Fatal("internal details exposed to operator")
		}
	}
}

// Errors rejected before the relay handler (auth, budgets in middleware) go
// through WriteGatewayBody; they follow the same per-wire rule as the relay.
func TestGatewayBodyInsufficientQuotaPerWire(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		path   string
		status int
		typ    string
	}{
		{"/v1/messages", http.StatusPaymentRequired, "billing_error"},
		{"/v1/chat/completions", http.StatusPaymentRequired, "insufficient_quota"},
		{"/v1/responses", http.StatusPaymentRequired, "insufficient_quota"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, test.path, nil)
		AbortGateway(c, types.NewErrorWithStatusCode(errors.New("empty"), types.ErrorCodeInsufficientQuota, http.StatusTooManyRequests))
		if w.Code != test.status {
			t.Fatalf("%s: status = %d, want %d", test.path, w.Code, test.status)
		}
		if got := w.Header().Get(HeaderShouldRetry); got != "false" {
			t.Fatalf("%s: x-should-retry = %q, want false", test.path, got)
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if got := errorObject(body)["type"]; got != test.typ {
			t.Fatalf("%s: type = %v, want %s", test.path, got, test.typ)
		}
	}
}

func TestConsoleEnvelopeCarriesNoRetryOnlyForWalletRows(t *testing.T) {
	w, _ := write(t, types.Err(types.ErrorCodeInsufficientQuota), false)
	if got := w.Header().Get(HeaderShouldRetry); got != "false" {
		t.Fatalf("wallet x-should-retry = %q, want false", got)
	}
	w, _ = write(t, types.Err(types.ErrorCodeInvalidRequest), false)
	if got := w.Header().Get(HeaderShouldRetry); got != "" {
		t.Fatalf("invalid request carries x-should-retry %q", got)
	}
}

func TestProxySafeJSONStatus(t *testing.T) {
	for _, enabled := range []string{"true", "false"} {
		t.Setenv("LAZU_PROXY_SAFE_ERRORS", enabled)
		for _, status := range []int{400, 429, 500, 502, 503, 504} {
			for _, path := range []string{"/v1/messages", "/v1/chat/completions"} {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", path, nil)
				c.Header(HeaderShouldRetry, "false")
				WriteGatewayBody(c, status, Body{RequestID: "req_probe", Code: "probe"})
				want, orig := status, ""
				if enabled == "true" && (status == 502 || status == 504) {
					want = 503
					orig = strconv.Itoa(status)
				}
				if w.Code != want || w.Header().Get("X-Lazu-Original-Status") != orig || w.Header().Get(HeaderShouldRetry) != "false" || !strings.Contains(w.Body.String(), "req_probe") {
					t.Fatal(w.Code, w.Header(), w.Body.String())
				}
			}
		}
	}
}

func TestActionPrecedence(t *testing.T) {
	for _, tc := range []struct {
		status  int
		blocked bool
		action  string
	}{{429, false, "retry"}, {429, true, "check_result"}, {503, true, "check_result"}, {502, false, "check_result"}, {409, false, "check_result"}} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Header("Retry-After", "7")
		ApplyAction(c, types.ErrorCodeUpstreamError, tc.status, tc.blocked)
		if w.Header().Get("X-Lazu-Action") != tc.action || (w.Header().Get(HeaderShouldRetry) == "false") != (tc.action != "retry") || (w.Header().Get("Retry-After") != "") != (tc.action == "retry") {
			t.Fatal(w.Header())
		}
	}
}

func TestBlockedAdviceDoesNotEncourageAnotherSubmission(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Header(HeaderShouldRetry, "false")
	if got := SafeMessage(c, "Please try again."); strings.Contains(got, "try again") {
		t.Fatal(got)
	}
	c.Header("X-Lazu-Action", "poll")
	if got := SafeMessage(c, "timeout"); !strings.Contains(got, "Location") {
		t.Fatal(got)
	}
}
