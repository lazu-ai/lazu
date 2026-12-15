package controller

import "testing"

func TestOutageRequiresAttempt(t *testing.T) {
	for _, status := range []int{400, 401, 402, 403, 404, 408, 422, 429, 500, 502, 503, 504} {
		if eligibleBackupFailure(status, false) || eligibleBackupFailure(status, true) != (status >= 429) {
			t.Fatalf("status %d", status)
		}
	}
}
