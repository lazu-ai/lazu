package model

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestPostgresAccountTelemetryPreservesActivityAndPayerWindows(t *testing.T) {
	core, db := postgresTelemetryFixture(t)
	if err := db.Transaction(func(tx *gorm.DB) error { return partitionTelemetryTableTx(tx, telemetryPartitionSpecs[0]) }); err != nil {
		t.Fatal(err)
	}
	start := monthStart(time.Now()).AddDate(0, -1, 0).Unix()
	t.Setenv("LAZU_LOG_PARTITION_PRUNING", "true")
	users := make([]User, activeConsumerBatchSize+3)
	for i := range users {
		id := i + 1
		users[i] = User{Id: id, Username: fmt.Sprintf("account-telemetry-%d", id),
			PublicID: fmt.Sprintf("usr_account_telemetry_%d", id)}
	}
	if err := core.Session(&gorm.Session{SkipHooks: true}).CreateInBatches(&users, 100).Error; err != nil {
		t.Fatal(err)
	}
	first, second, deleted := activeConsumerBatchSize+1, activeConsumerBatchSize+2, activeConsumerBatchSize+3
	if err := core.Model(&User{}).Where("id = ?", deleted).Update("deleted_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	log := func(id, actor, payer, kind int, at, requestTS int64, amount int64) error {
		return db.Exec(`INSERT INTO logs
			(id, public_id, user_id, payer_user_id, type, created_at, request_ts, amount_microusd)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, fmt.Sprintf("account_log_%d", id), actor, payer, kind, at, requestTS, amount).Error
	}
	for _, row := range []struct {
		id, actor, payer, kind int
		at, requestTS, amount  int64
	}{
		{1, first, second, LogTypeConsume, start, start * 1000, 0},
		{2, first, second, LogTypeConsume, start + 10, (start + 10) * 1000, 8},
		{3, second, 0, LogTypeConsume, start + 20, (start + 20) * 1000, 5},
		{4, first, 0, LogTypeConsume, start + 30, (start + 30) * 1000, -2},
		{5, deleted, 0, LogTypeConsume, start + 40, 0, 20},
		{6, 1, second, LogTypeConsume, start - 1, (start - 1) * 1000, 50},
		{7, 2, second, LogTypeError, start + 50, (start + 50) * 1000, 50},
		{8, second, second, LogTypeConsume, start + 60, (start + 60) * 1000, 50},
		{9, 99999, second, LogTypeConsume, start + 70, (start + 70) * 1000, 50},
		{10, second, second, LogTypeConsume, start + 20, (start - 2*86400) * 1000, 7},
		{11, second, second, LogTypeConsume, start + 25, (start + 3*86400) * 1000, 9},
	} {
		if err := log(row.id, row.actor, row.payer, row.kind, row.at, row.requestTS, row.amount); err != nil {
			t.Fatal(err)
		}
	}
	var active []int
	if err := forEachActiveConsumerIDBatch(start, func(ids []int) error {
		active = append(active, ids...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []int{first, second, deleted}; !reflect.DeepEqual(active, want) {
		t.Fatalf("active accounts = %v, want %v", active, want)
	}
	spend, err := PayerSpendBetween(context.Background(), time.Unix(start, 0), time.Unix(start+60, 0))
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(spend, func(i, j int) bool { return spend[i].PayerUserID < spend[j].PayerUserID })
	want := []PayerSpendWindow{
		{PayerUserID: second, Spend: 29, FirstAt: start, LastAt: start + 25},
		{PayerUserID: deleted, Spend: 20, FirstAt: start + 40, LastAt: start + 40},
	}
	if !reflect.DeepEqual(spend, want) {
		t.Fatalf("payer spend = %+v, want %+v", spend, want)
	}
}
