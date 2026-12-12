package alerting

import (
	"strings"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

func TestStandbyReportChangeAndRecoveryAreDeduplicated(t *testing.T) {
	oldNow, oldPost, oldRedis := nowFunc, postText, common.RedisEnabled
	common.RedisEnabled = false
	nowFunc = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	var messages []string
	postText = func(message string) error { messages = append(messages, message); return nil }
	t.Cleanup(func() { nowFunc, postText, common.RedisEnabled = oldNow, oldPost, oldRedis })
	observation := StandbyObservation{Model: "test-model", Lane: "stable", ChannelID: 31, ChannelName: "backup", Role: "backup", Degraded: true, ConsecutiveFailures: 3, Error: "upstream status 503", ServingChannelID: 30}
	ObserveStandby(observation)
	ObserveStandby(observation)
	if len(messages) != 1 || !strings.Contains(messages[0], "用户无影响") {
		t.Fatalf("report: %+v", messages)
	}
	observation.Error = "upstream status 401"
	ObserveStandby(observation)
	ObserveStandby(observation)
	if len(messages) != 2 {
		t.Fatalf("changed error must notify once: %+v", messages)
	}
	observation.Degraded, observation.Recovered = false, true
	ObserveStandby(observation)
	ObserveStandby(observation)
	if len(messages) != 3 || !strings.Contains(messages[2], "恢复") {
		t.Fatalf("resolve: %+v", messages)
	}
}
