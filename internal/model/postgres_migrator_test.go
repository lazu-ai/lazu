package model

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A second AutoMigrate of an unchanged model must not alter its columns:
// GORM once misread DEFAULT ” and re-altered every such column each run.
func TestPostgresAutoMigrateLeavesEmptyDefaultsAlone(t *testing.T) {
	_, telemetry := postgresTelemetryFixture(t)
	type emptyDefaultProbe struct {
		ID   int
		Name string `gorm:"size:64;index;default:''"`
		Note string `gorm:"type:text;not null;default:''"`
	}
	if err := telemetry.AutoMigrate(&emptyDefaultProbe{}); err != nil {
		t.Fatal(err)
	}
	recorder := &statementRecorder{Interface: logger.Discard}
	if err := telemetry.Session(&gorm.Session{Logger: recorder}).AutoMigrate(&emptyDefaultProbe{}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range recorder.statements() {
		if strings.Contains(statement, "ALTER") {
			t.Fatalf("second AutoMigrate ran %s", statement)
		}
	}
}

type statementRecorder struct {
	logger.Interface
	mu  sync.Mutex
	sql []string
}

func (r *statementRecorder) LogMode(logger.LogLevel) logger.Interface { return r }

func (r *statementRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	statement, _ := fc()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sql = append(r.sql, statement)
}

func (r *statementRecorder) statements() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sql...)
}
