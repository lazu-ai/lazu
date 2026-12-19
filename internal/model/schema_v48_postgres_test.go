package model

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestPostgresSchema48OnlinePrefill(t *testing.T) {
	_, db := schema37PostgresFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Hour).Unix()
	old, recent := now-10*secondsInDay, now-3600
	must(db.Exec(`INSERT INTO logs(id,public_id,request_ts,created_at,type,amount_microusd)
 SELECT n,'fixture-'||n,at*1000,at,CASE WHEN n IN (1,2) THEN 6 ELSE 2 END,7
 FROM (SELECT n, CASE WHEN n=2 THEN ?::bigint ELSE ?::bigint+n%1800 END AS at FROM generate_series(1,50000) n) f`, recent, old).Error)
	must(db.Exec("ANALYZE logs").Error)
	// A failed concurrent build leaves an invalid child behind. Use
	// duplicate values to reproduce that failure without editing pg_index.
	partition := "logs_" + time.Unix(old, 0).UTC().Format("200601")
	if err := db.Exec("CREATE UNIQUE INDEX CONCURRENTLY " + partition + "_idx_logs_client_page ON " + partition + " (type)").Error; err == nil {
		t.Fatal("expected duplicate type values")
	}
	// An unrelated partial index with the same columns cannot serve exports.
	must(db.Exec("CREATE INDEX unrelated_page ON logs (created_at,id) WHERE type=5").Error)
	type writes struct {
		n   int
		max time.Duration
		err error
	}
	done := make(chan writes, 1)
	stop := make(chan struct{})
	started := make(chan struct{})
	go func() {
		var result writes
		defer func() { done <- result }()
		for {
			at := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			result.err = db.WithContext(ctx).Exec(`INSERT INTO logs(id,public_id,request_ts,created_at,type) VALUES (?, ?, ?, ?,2)`, 50001+result.n, "writer-"+at.Format("150405.000000000"), now*1000, now).Error
			cancel()
			if result.n == 0 {
				close(started)
			}
			if result.err != nil {
				return
			}
			result.n++
			result.max = max(result.max, time.Since(at))
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	<-started
	before := time.Now()
	err := PrefillSchema48(t.Context(), db)
	close(stop)
	writer := <-done
	must(writer.err)
	must(err)
	if writer.n < 2 {
		t.Fatal("no concurrent insert during prefill")
	}
	t.Logf("prefill=%v inserts=%d slowest=%v", time.Since(before), writer.n, writer.max)
	var marker SchemaVersion
	must(db.Where("scope=?", usageExportPrefillMarker).Take(&marker).Error)
	if marker.AppliedAt.Before(before.Add(-time.Millisecond)) || marker.AppliedAt.After(time.Now()) {
		t.Fatal(marker)
	}
	for _, index := range usageExportLogIndexes {
		valid, err := logsHasValidIndexOn(db, index)
		must(err)
		if !valid || !validLogIndex(t, db, index.name) {
			var defs []string
			must(db.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname=current_schema() AND tablename='logs'").Scan(&defs).Error)
			t.Fatalf("missing %s: %v", index.name, defs)
		}
	}
	if !validLogIndex(t, db, "idx_usage_slice_client") {
		t.Fatal("missing slice index")
	}
	read := func(hour int64) (int64, int64, string) {
		var row struct {
			N, Cost  int64
			Revision string
		}
		must(db.Raw("SELECT request_count AS n,amount_microusd AS cost,xmin::text AS revision FROM dashboard_usage_hourly_slices WHERE log_type=6 AND bucket_hour=?", hour).Scan(&row).Error)
		return row.N, row.Cost, row.Revision
	}
	n, cost, revision := read(old)
	if n != 1 || cost != 7 {
		t.Fatal("missing historical refund")
	}
	// A late write shares the prefilled refund's exact hour and dimensions.
	must(db.Exec("INSERT INTO logs(id,public_id,request_ts,created_at,type,amount_microusd) VALUES (999999,'late',0,?,6,11)", recent).Error)
	// Compare the detail reads on the same data before the stopped step.
	for _, probe := range []struct {
		label string
		from  int64
		n     int
	}{
		{"all refunds", 1, 3}, {"refund tail", dashboardRollupHour(marker.AppliedAt.Unix() - secondsInDay), 2},
	} {
		query := db.Model(&Log{}).Select("created_at,amount_microusd").Where("type=6 AND created_at>=? AND created_at<=?", probe.from, time.Now().Unix())
		measureLogQuery(t, db, probe.label, query, probe.n)
	}
	var ddl []string
	must(db.Callback().Raw().Before("gorm:raw").Register("test:stopped-index-ddl", func(tx *gorm.DB) {
		sql := strings.ToUpper(tx.Statement.SQL.String())
		if strings.HasPrefix(sql, "CREATE INDEX") || strings.HasPrefix(sql, "DROP INDEX") || strings.HasPrefix(sql, "ALTER INDEX") {
			ddl = append(ddl, sql)
		}
	}))
	before = time.Now()
	must(migrateUsageExports(db))
	t.Logf("stopped=%v index statements=%d", time.Since(before), len(ddl))
	if len(ddl) > 0 {
		t.Fatal(ddl)
	}
	if _, _, after := read(old); after != revision {
		t.Fatal("stopped step revisited old refunds")
	}
	if n, cost, _ := read(recent); n != 2 || cost != 18 {
		t.Fatalf("tail count=%d cost=%d", n, cost)
	}
	must(migrateUsageExports(db))
}

func TestPostgresSchema48WithoutPrefill(t *testing.T) {
	_, db := schema37PostgresFixture(t)
	if err := db.Exec("INSERT INTO logs(id,public_id,request_ts,created_at,type,amount_microusd) VALUES (1,'old',0,3601,6,7)").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateUsageExports(db); err != nil {
		t.Fatal(err)
	}
	for _, idx := range usageExportLogIndexes {
		if !validLogIndex(t, db, idx.name) {
			t.Fatal(idx.name)
		}
	}
	var s DashboardUsageHourlySlice
	if err := db.Where("log_type=6 AND bucket_hour=3600").Take(&s).Error; err != nil || s.RequestCount != 1 || s.AmountMicrousd != 7 {
		t.Fatalf("%+v %v", s, err)
	}
}
