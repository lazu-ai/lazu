package model

import (
	"strings"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

func TestPostgresFingerprintReads(t *testing.T) {
	db, _ := postgresTelemetryFixture(t)
	old := common.UsingPostgreSQL
	common.UsingPostgreSQL = true
	t.Cleanup(func() { common.UsingPostgreSQL = old })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&Model{}))
	must(db.Create(&Channel{Id: 7, Key: "test", Name: "test", Status: common.ChannelStatusEnabled}).Error)
	must(db.Create(&Ability{ChannelId: 7, Group: ChannelLaneStable, Model: "sample", Enabled: true, Role: AbilityRolePrimary}).Error)
	before, err := LoadFingerprintRoutes(nil)
	must(err)
	if len(before) != 1 || before[0].CheckedAt != nil {
		t.Fatalf("pre-migration: %+v", before)
	}
	must(db.AutoMigrate(&RouteFingerprintCheck{}))
	at := time.Now().UTC().Truncate(time.Second)
	must(db.Exec(`INSERT INTO route_fingerprint_check(channel_id,lane,model_name,checked_at,state,skipped)
 SELECT CASE WHEN i%100=0 THEN 7 ELSE 8 END, 'stable','sample',?::timestamptz-i*interval '1 hour','consistent',i=0 FROM generate_series(0,99999) i`, at).Error)
	must(db.Exec("ANALYZE route_fingerprint_check").Error)
	routes, err := LoadFingerprintRoutes(nil)
	must(err)
	if len(routes) != 1 || !routes[0].LastAttempt.Equal(at) || !routes[0].CheckedAt.Equal(at.Add(-100*time.Hour)) {
		t.Fatalf("latest: %+v", routes)
	}
	history, err := FingerprintHistory(routes[0].RouteObservationCell)
	must(err)
	if len(history) != 14 || !history[13].CheckedAt.Equal(at.Add(-1400*time.Hour)) {
		t.Fatal(history)
	}
	baseline := db.Model(&RouteFingerprintCheck{}).Select("channel_id,lane,model_name,checked_at,state").
		Where("checked_at>=? AND NOT skipped", at.Add(-720*time.Hour)).Order("checked_at,id")
	measureLogQuery(t, db, "30 days", baseline, 720)
	for _, interval := range []time.Duration{24 * time.Hour, 168 * time.Hour} {
		from, through := at.Add(-10*interval), at.Add(-interval)
		rows, err := FingerprintChecksBetween(from, through)
		must(err)
		want := int(9*interval/time.Hour) + 1
		if len(rows) != want || !rows[0].CheckedAt.Equal(from) || !rows[want-1].CheckedAt.Equal(through) {
			t.Fatalf("interval %s: got %d checks", interval, len(rows))
		}
		q := fingerprintChecksQuery(from, through)
		measureLogQuery(t, db, interval.String(), q, want)
		nodes := explainLogPage(t, db, q)
		if logRowsRead(nodes) > float64(want) || !strings.Contains(toJSON(nodes), "idx_route_fingerprint_check_checked_at") {
			t.Fatalf("expected a bounded time index scan: %s", toJSON(nodes))
		}
	}
	var plan []string
	must(db.Raw(`EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM route_fingerprint_check WHERE channel_id=7 AND lane='stable' AND model_name='sample' AND NOT skipped ORDER BY checked_at DESC,id DESC LIMIT 14`).Scan(&plan).Error)
	t.Log(strings.Join(plan, "\n"))
	if !strings.Contains(strings.Join(plan, " "), "idx_fingerprint_cell") {
		t.Fatal("history missed cell index")
	}
}
