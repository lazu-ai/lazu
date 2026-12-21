package model

import (
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/setting"
	"gorm.io/gorm"
)

const (
	FingerprintConsistent   = "consistent"
	FingerprintInconsistent = "inconsistent"
	FingerprintInconclusive = "inconclusive"
)

type RouteFingerprintCheck struct {
	ID            int64     `gorm:"primaryKey"`
	ChannelId     int       `gorm:"not null;index:idx_fingerprint_cell,priority:1"`
	Lane          string    `gorm:"type:varchar(64);not null;index:idx_fingerprint_cell,priority:2"`
	ModelName     string    `gorm:"type:varchar(255);not null;index:idx_fingerprint_cell,priority:3"`
	CheckedAt     time.Time `gorm:"not null;index;index:idx_fingerprint_cell,priority:4"`
	State         string    `gorm:"type:varchar(16);not null"`
	Reason        string    `gorm:"type:varchar(16);not null;default:''"`
	Skipped       bool      `gorm:"not null;default:false"`
	ReferenceID   string    `gorm:"type:varchar(255)"`
	ClosestID     string    `gorm:"type:varchar(255)"`
	RunnerUpID    string    `gorm:"type:varchar(255);not null;default:''"`
	ClaimedRank   int
	BankBuiltAt   string `gorm:"type:varchar(32)"`
	ValidAnswers  int
	ReturnedModel string  `gorm:"type:varchar(255)"`
	CostUSD       float64 `gorm:"type:decimal(20,10)"`
	Detail        string  `gorm:"type:text"`
}

func (RouteFingerprintCheck) TableName() string { return "route_fingerprint_check" }

func FingerprintTableReady() bool {
	return CoreDB() != nil && CoreDB().Migrator().HasTable(&RouteFingerprintCheck{})
}

type FingerprintRoute struct {
	RouteObservationCell `gorm:"embedded"`
	ChannelName          string
	LastAttempt          *time.Time
	CheckedAt            *time.Time
	State                string
	ClosestID            string
	RunnerUpID           string
	Reason               string
}

// LoadFingerprintRoutes uses two indexed seeks per live route in one statement.
// A skipped attempt moves the retry clock but cannot replace the last verdict.
func LoadFingerprintRoutes(only *RouteObservationCell) ([]FingerprintRoute, error) {
	db := CoreDB()
	lane := abilityGroupColumn()
	fields := lane + " AS lane, abilities.model AS model_name, abilities.channel_id, channels.name AS channel_name"
	q := db.Table("abilities").Joins("JOIN channels ON channels.id=abilities.channel_id AND channels.status=?", common.ChannelStatusEnabled).
		Where("abilities.enabled AND abilities.role IN ? AND "+lane+" IN ?", []string{AbilityRolePrimary, AbilityRoleBackup}, setting.EnabledLaneSlugs())
	if only != nil {
		q = q.Where("abilities.channel_id=? AND "+lane+"=? AND abilities.model=?", only.ChannelId, only.Lane, only.ModelName)
	}
	if FingerprintTableReady() {
		seek := "SELECT f.id FROM route_fingerprint_check f WHERE f.channel_id=abilities.channel_id AND f.lane=" + lane + " AND f.model_name=abilities.model"
		order := " ORDER BY f.checked_at DESC, f.id DESC LIMIT 1)"
		q = q.Joins("LEFT JOIN route_fingerprint_check a ON a.id=(" + seek + order).
			Joins("LEFT JOIN route_fingerprint_check v ON v.id=(" + seek + " AND NOT f.skipped" + order)
		fields += ", a.checked_at AS last_attempt,v.checked_at,v.state,v.closest_id,v.runner_up_id,v.reason"
	}
	var routes []FingerprintRoute
	if err := q.Select(fields).Order("abilities.channel_id," + lane + ",abilities.model").Scan(&routes).Error; err != nil || len(routes) == 0 {
		return routes, err
	}
	names := make(map[string]bool)
	var metas []Model
	catalog := db.Select("model_name,tags,modalities")
	if only != nil {
		catalog = catalog.Where("model_name IN ?", []string{only.ModelName, NormalizePricingModelName(only.ModelName)})
	}
	if err := catalog.Find(&metas).Error; err != nil {
		return nil, err
	}
	for _, m := range metas {
		out := m.Modalities.Output
		if m.Modalities.IsZero() {
			out = DeriveModality(m.Tags).Output
		}
		names[m.ModelName] = len(out) == 1 && out[0] == "text"
	}
	text := routes[:0]
	for _, r := range routes {
		ok, known := names[r.ModelName]
		if !known {
			ok, known = names[NormalizePricingModelName(r.ModelName)]
		}
		if (ok || !known) && !common.IsDecisionModel(r.ModelName) && !common.IsVideoGenerationModel(r.ModelName) && !common.IsEmbeddingModel(r.ModelName) && !common.IsImageGenerationModel(r.ModelName) {
			text = append(text, r)
		}
	}
	return text, nil
}

func FingerprintHistory(cell RouteObservationCell) ([]RouteFingerprintCheck, error) {
	var rows []RouteFingerprintCheck
	if !FingerprintTableReady() {
		return rows, nil
	}
	err := CoreDB().Where("channel_id=? AND lane=? AND model_name=? AND NOT skipped", cell.ChannelId, cell.Lane, cell.ModelName).
		Order("checked_at DESC,id DESC").Limit(14).Find(&rows).Error
	return rows, err
}

func fingerprintChecksQuery(since, through time.Time) *gorm.DB {
	return CoreDB().Model(&RouteFingerprintCheck{}).Select("channel_id,lane,model_name,checked_at,state").
		Where("checked_at>=? AND checked_at<=? AND NOT skipped", since, through).Order("checked_at,id")
}

// FingerprintChecksBetween reads prior rounds only after LoadFingerprintRoutes
// found a verdict. Both endpoints are inclusive.
func FingerprintChecksBetween(since, through time.Time) ([]RouteFingerprintCheck, error) {
	var rows []RouteFingerprintCheck
	err := fingerprintChecksQuery(since, through).Find(&rows).Error
	return rows, err
}
