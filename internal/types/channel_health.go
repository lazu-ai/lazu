package types

import (
	"net/http"
	"sort"
	"strings"
)

// ChannelHealthVerdict converts a completed relay result into the two facts
// persisted for channel-health aggregation. Keeping this decision in Go means
// the SQL readers do not have to duplicate the error catalog's taxonomy.
//
// Eligible is false for gateway-local failures, caller cancellations, content
// policy refusals, context-window errors and ordinary 4xx responses. Failed is
// true only when eligible provider evidence represents a channel fault.
func ChannelHealthVerdict(statusCode int, errorCode ErrorCode, providerAttempted bool) (eligible bool, failed bool) {
	if !providerAttempted {
		return false, false
	}
	if errorCode != "" {
		if IsChannelHealthCallerFault(errorCode) {
			return false, false
		}
		// Invalid credentials are channel configuration evidence even though
		// providers commonly report them with an ordinary 401 or 403. Treating
		// all non-429 4xx responses as caller faults would hide a broken key.
		if errorCode == ErrorCodeChannelInvalidKey {
			return true, true
		}
		// An exhausted provider account is the route failing until someone
		// tops it up, whatever status the provider chose to report it with.
		if errorCode == ErrorCodeUpstreamBillingFailed {
			return true, true
		}
		// A stream may already have committed HTTP 200 before the provider
		// disconnects or emits an error frame. The recorded error is the only
		// durable failure signal in that case.
		if statusCode >= 200 && statusCode < 300 {
			return true, true
		}
	}
	switch {
	case statusCode == http.StatusSwitchingProtocols:
		return true, false
	case statusCode >= 200 && statusCode < 300:
		return true, false
	case statusCode == 429:
		return true, true
	// The gateway answers its own customers' insufficient balance before any
	// provider is attempted, so a 402 that reaches here came from upstream: our
	// account there has run dry. That is the route failing, and it does not
	// recover until someone tops it up.
	case statusCode == http.StatusPaymentRequired:
		return true, true
	case statusCode >= 500 || statusCode <= 0:
		return true, true
	default:
		return false, false
	}
}

// IsChannelHealthCallerFault is shared by live verdicts and historical readers.
// Provider credentials and billing are operator faults despite their 4xx status.
func IsChannelHealthCallerFault(code ErrorCode) bool {
	switch code {
	case "", ErrorCodeChannelInvalidKey, ErrorCodeUpstreamBillingFailed:
		return false
	case ErrorCodeDownstreamWriteFailed, ErrorCodeGatewayOverloaded, ErrorCodeVideoStagingFailed:
		return true
	}
	category := GetFallbackCategory(code)
	status := StatusForCode(code, 0)
	return category == FallbackContentPolicy || category == FallbackContextWindow ||
		(status >= 400 && status < 500 && status != http.StatusTooManyRequests)
}

func ChannelHealthCallerFaultCodes() []ErrorCode {
	catalogMu.RLock()
	codes := make([]ErrorCode, 0, len(Catalog))
	for code := range Catalog {
		codes = append(codes, code)
	}
	catalogMu.RUnlock()
	result := codes[:0]
	for _, code := range codes {
		if IsChannelHealthCallerFault(code) {
			result = append(result, code)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

// Probe diagnostics may append an upstream status or interpolate details. Match
// the catalog's stable prefix, never a provider's status alone.
func ChannelHealthCallerFaultProbePrefixes() []string {
	seen := map[string]bool{}
	for _, code := range ChannelHealthCallerFaultCodes() {
		message := CatalogMessage(code, nil)
		spec, _ := lookupSpec(code)
		if index := strings.Index(spec.Template, "{"); index > 0 && len(strings.TrimSpace(spec.Template[:index])) >= 16 {
			message = spec.Template[:index]
		}
		if message = strings.ToLower(strings.TrimSpace(message)); message != "" {
			seen[message] = true
		}
	}
	result := make([]string, 0, len(seen))
	for prefix := range seen {
		result = append(result, prefix)
	}
	sort.Strings(result)
	return result
}

// These phrases cover historical unnormalized content-policy diagnostics.
func ChannelHealthCallerFaultProbePhrases() []string {
	return []string{"blocked by the model's safety filter", "maximum context length", "context length exceeded", "protocol unsupported", "unsupported protocol"}
}

func IsChannelHealthCallerFaultProbe(message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	for _, prefix := range ChannelHealthCallerFaultProbePrefixes() {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	for _, phrase := range ChannelHealthCallerFaultProbePhrases() {
		if strings.Contains(message, phrase) {
			return true
		}
	}
	return false
}
