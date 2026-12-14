package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/dto"
	"gorm.io/gorm/clause"
)

// BenchmarkSnapshot is one shared Core row. Claiming a UTC day never touches
// the last successful payload, even if the process exits during the fetch.
type BenchmarkSnapshot struct {
	Source     string `gorm:"primaryKey;size:32"`
	ClaimedDay string `gorm:"size:10;not null"`
	Payload    string `gorm:"type:text;not null"`
}

const benchmarkSource = "openrouter"
const benchmarkURL = "https://openrouter.ai/api/v1/models"

var claudeVersion = regexp.MustCompile(`^(claude-(?:opus|sonnet|haiku|fable)-[0-9]+)-([0-9]+)$`)

// Only known catalog families map to an exact, provider-qualified id.
// Preserve every suffix (including dates); never fall back to a sibling.
func openRouterID(name string) string {
	if strings.ContainsAny(name, "/:") {
		return ""
	}
	family, _, ok := strings.Cut(name, "-")
	if !ok {
		return ""
	}
	switch family {
	case "claude":
		return "anthropic/" + claudeVersion.ReplaceAllString(name, "$1.$2")
	case "gpt", "o1", "o3", "o4":
		return "openai/" + name
	case "gemini", "gemma":
		return "google/" + name
	case "deepseek":
		return "deepseek/" + name
	case "grok":
		return "x-ai/" + name
	case "glm":
		return "z-ai/" + name
	case "kimi":
		return "moonshotai/" + name
	case "minimax", "MiniMax":
		return "minimax/" + strings.ToLower(name)
	}
	if strings.HasPrefix(name, "qwen") {
		return "qwen/" + name
	}
	return ""
}

type benchmarkData map[string]*dto.Benchmarks

func loadBenchmarkData(row BenchmarkSnapshot) (benchmarkData, error) {
	data := benchmarkData{}
	if row.Payload != "" {
		if err := json.Unmarshal([]byte(row.Payload), &data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func CatalogBenchmarks(ctx context.Context) (map[string]*dto.Benchmarks, error) {
	if CoreDB() == nil {
		return nil, nil
	}
	var row BenchmarkSnapshot
	if err := CoreDB().WithContext(ctx).Where("source = ?", benchmarkSource).Find(&row).Error; err != nil {
		return nil, err
	}
	return loadBenchmarkData(row)
}

func SyncBenchmarks(ctx context.Context) error {
	return syncBenchmarks(ctx, benchmarkURL, time.Now().UTC())
}

func syncBenchmarks(ctx context.Context, url string, now time.Time) error {
	db := CoreDB().WithContext(ctx)
	claim := BenchmarkSnapshot{Source: benchmarkSource, ClaimedDay: now.UTC().Format(time.DateOnly), Payload: "{}"}
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "source"}},
		DoUpdates: clause.AssignmentColumns([]string{"claimed_day"}),
		Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "benchmark_snapshots.claimed_day < excluded.claimed_day"}}},
	}).Create(&claim)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}

	names, err := listCatalogModelNames(db)
	if err != nil {
		return err
	}
	previous, err := CatalogBenchmarks(ctx)
	if err != nil {
		return err
	}
	byID := map[string][]string{}
	next := benchmarkData{}
	for _, name := range names {
		if id := openRouterID(name); id != "" {
			byID[id] = append(byID[id], name)
			if old := previous[name]; old != nil {
				next[name] = old
			}
		}
	}
	if len(byID) == 0 {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OpenRouter models HTTP %d", resp.StatusCode)
	}
	const limit = 16 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(body) > limit {
		return errors.New("OpenRouter model list too large")
	}
	if err := mergeBenchmarks(body, byID, next, now); err != nil {
		return err
	}
	payload, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return db.Model(&BenchmarkSnapshot{}).Where("source = ? AND claimed_day = ?", claim.Source, claim.ClaimedDay).Update("payload", string(payload)).Error
}

func mergeBenchmarks(body []byte, byID map[string][]string, next benchmarkData, now time.Time) error {
	var list struct {
		Data []struct {
			ID         string `json:"id"`
			Benchmarks struct {
				AA    map[string]*float64    `json:"artificial_analysis"`
				Arena []dto.DesignArenaEntry `json:"design_arena"`
			} `json:"benchmarks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return err
	}
	updated := 0
	for _, item := range list.Data {
		names := byID[item.ID]
		if len(names) == 0 {
			continue
		}
		aa := map[string]float64{}
		for k, v := range item.Benchmarks.AA {
			if v != nil && strings.HasSuffix(k, "_index") {
				aa[k] = *v
			}
		}
		scores := &dto.Benchmarks{Source: benchmarkSource, AsOf: now.UTC().Format(time.RFC3339), ArtificialAnalysis: aa, DesignArena: item.Benchmarks.Arena}
		for _, entry := range scores.DesignArena {
			if entry.Arena == "" || entry.Category == "" || entry.Rank <= 0 {
				return fmt.Errorf("invalid Design Arena entry for %s", item.ID)
			}
		}
		if len(aa) == 0 && len(scores.DesignArena) == 0 {
			continue
		}
		for _, name := range names {
			next[name] = scores
			updated++
		}
	}
	if updated == 0 {
		return errors.New("OpenRouter returned no mapped benchmarks")
	}
	return nil
}
