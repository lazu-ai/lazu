package model

import "math"

// MinOutputSpanMs is the shortest output span that measures generation. A
// reply that arrives in one burst only measures delivery.
const MinOutputSpanMs = 500

// OutputTokensPerSecond divides the tokens that arrived inside the span by
// the interval between the first and last upstream output events, even for a
// synchronous caller. Pass the pair from AnswerSpeedSample.
func OutputTokensPerSecond(tokens, spanMs int64) (float64, bool) {
	if tokens < 2 || spanMs < MinOutputSpanMs {
		return 0, false
	}
	return float64(tokens) * 1000 / float64(spanMs), true
}

// AnswerSpeedSample measures a reply with reasoning on its answer alone:
// answer tokens over the time from the first answer token to the last output.
// Reasoning may be hidden or only summarized, so its tokens need not have
// arrived inside the span. Without reasoning the pair is returned unchanged.
func AnswerSpeedSample(tokens int64, reasoning, ttftMs, answerTTFTMs *int, spanMs int64) (int64, int64) {
	if reasoning == nil || *reasoning <= 0 || answerTTFTMs == nil {
		return tokens, spanMs
	}
	tokens = max(tokens-int64(*reasoning), 0)
	if ttftMs != nil && *answerTTFTMs > *ttftMs {
		spanMs -= int64(*answerTTFTMs - *ttftMs)
	}
	return tokens, spanMs
}

// answerSpeedSQL is AnswerSpeedSample over column expressions. It returns
// the token and span expressions, portable to SQLite and PostgreSQL.
func answerSpeedSQL(tokens, reasoning, ttft, answer, span string) (string, string) {
	measured := "COALESCE(" + reasoning + ", 0) > 0 AND " + answer + " IS NOT NULL"
	return "CASE WHEN " + measured + " THEN CASE WHEN " + tokens + " > " + reasoning +
			" THEN " + tokens + " - " + reasoning + " ELSE 0 END ELSE " + tokens + " END",
		"CASE WHEN " + measured + " AND " + answer + " > COALESCE(" + ttft + ", " + answer + ") THEN " +
			span + " - (" + answer + " - " + ttft + ") ELSE " + span + " END"
}

// OutputSpeedHistogram uses the same logarithmic buckets as TTFT, in
// tenths of a token/s. Merge counts before ranking across hours or routes.
type OutputSpeedHistogram struct {
	Bins routeHealthHistogram
}

func (h *OutputSpeedHistogram) Add(tokens, spanMs int64) {
	if speed, ok := OutputTokensPerSecond(tokens, spanMs); ok {
		h.Bins[routeHealthBucketFor(speed*10)]++
	}
}

func (h *OutputSpeedHistogram) Merge(other *OutputSpeedHistogram) {
	h.Bins.merge(&other.Bins)
}

func (h *OutputSpeedHistogram) P50() *float64 {
	if h.Bins.total() == 0 {
		return nil
	}
	value := math.Round(h.Bins.quantile(.5)) / 10
	return &value
}

func (h *OutputSpeedHistogram) dashboardBuckets() string {
	if h.Bins.total() == 0 {
		return ""
	}
	return *encodeDashboardTTFTBuckets(h.Bins[:])
}

// StreamMetrics pools the measured samples of a set of routes.
type StreamMetrics struct {
	ttft  routeHealthHistogram
	Speed OutputSpeedHistogram
}

func (m *StreamMetrics) Merge(other *StreamMetrics) {
	m.ttft.merge(&other.ttft)
	m.Speed.Merge(&other.Speed)
}

func (m *StreamMetrics) Figures() BucketPerformance {
	f := BucketPerformance{TTFTP50Ms: m.ttft.quantile(.5), TTFTP95Ms: m.ttft.quantile(.95)}
	if speed := m.Speed.P50(); speed != nil {
		f.OutputTPS = *speed
	}
	return f
}
