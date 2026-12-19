package model

import "math"

// OutputTokensPerSecond includes reasoning. Only the interval between
// upstream output events measures generation, even for a synchronous caller.
func OutputTokensPerSecond(tokens, spanMs int64) (float64, bool) {
	if tokens < 2 || spanMs <= 0 {
		return 0, false
	}
	return float64(tokens) * 1000 / float64(spanMs), true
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
