package types

import "testing"

func TestChannelHealthCommittedStreamExcludesCatalogCallerFaults(t *testing.T) {
	for _, code := range ChannelHealthCallerFaultCodes() {
		if eligible, failed := ChannelHealthVerdict(200, code, true); eligible || failed {
			t.Errorf("%s: got %v/%v", code, eligible, failed)
		}
	}
	for _, code := range []ErrorCode{ErrorCodeChannelInvalidKey, ErrorCodeUpstreamBillingFailed, ErrorCodeBadResponseBody, ErrorCodeUpstreamError} {
		if eligible, failed := ChannelHealthVerdict(200, code, true); !eligible || !failed {
			t.Errorf("channel fault %s: got %v/%v", code, eligible, failed)
		}
	}
	for _, message := range []string{CatalogMessage(ErrorCodeBadRequestBody, nil) + " (upstream status 400)", "blocked by the model's safety filter", CatalogMessage(ErrorCodeContextLengthExceeded, nil), CatalogMessage(ErrorCodeProtocolBridgeUnsupported, nil)} {
		if !IsChannelHealthCallerFaultProbe(message) {
			t.Errorf("probe not excluded: %q", message)
		}
	}
	for _, code := range []ErrorCode{ErrorCodeChannelInvalidKey, ErrorCodeUpstreamBillingFailed, ErrorCodeBadResponseBody} {
		if IsChannelHealthCallerFaultProbe(CatalogMessage(code, nil)) {
			t.Errorf("channel fault probe excluded: %s", code)
		}
	}
}
