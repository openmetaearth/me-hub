package pruning

import "github.com/prometheus/client_golang/prometheus"

func metric(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc("mehub_app_"+name, help, labels, nil)
}

var (
	latestHeight     = metric("latest_height", "Committed application height at the last successful retention check.")
	earliestHeight   = metric("earliest_available_height", "Oldest application height observed loadable by the bounded scan.")
	continuousHeight = metric("earliest_continuous_height", "Estimated beginning of the retained range assuming prefix pruning.")
	retainedCount    = metric("retained_height_count", "Estimated retained application versions assuming prefix pruning.")
	keepRecent       = metric("pruning_keep_recent", "Effective pruning keep-recent option.")
	interval         = metric("pruning_interval", "Effective pruning interval in blocks.")
	strategy         = metric("pruning_strategy_info", "Effective pruning strategy.", "strategy")
	success          = metric("pruning_check_success", "Whether the most recent retention check succeeded.")
	checkedAt        = metric("pruning_last_check_timestamp_seconds", "Unix time of the most recent retention check.")
	succeededAt      = metric("pruning_last_success_timestamp_seconds", "Unix time of the last successful retention check, or zero.")
	gapDetected      = metric("pruning_gap_detected", "A sampled height contradicted continuous retention.")
)

func (m *Monitor) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{latestHeight, earliestHeight, continuousHeight, retainedCount,
		keepRecent, interval, strategy, success, checkedAt, succeededAt, gapDetected} {
		ch <- desc
	}
}

func (m *Monitor) Collect(ch chan<- prometheus.Metric) {
	r := m.snapshot()
	gauge := func(desc *prometheus.Desc, value float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labels...)
	}
	gauge(keepRecent, float64(r.Pruning.KeepRecent))
	gauge(interval, float64(r.Pruning.Interval))
	gauge(strategy, 1, r.Pruning.Strategy)
	gauge(checkedAt, float64(r.Detection.LastCheckedAt))
	gauge(succeededAt, float64(r.Detection.LastSuccessAt))
	gauge(success, boolGauge(r.Detection.CheckSuccess))
	if r.Detection.LastSuccessAt == 0 {
		return
	}
	gauge(latestHeight, float64(r.LatestHeight))
	gauge(earliestHeight, float64(r.EarliestAvailableHeight))
	gauge(gapDetected, boolGauge(r.Detection.GapDetected))
	if !r.Detection.GapDetected {
		gauge(continuousHeight, float64(r.EarliestContinuousHeight))
		gauge(retainedCount, float64(r.RetainedHeightCount))
	}
}

func boolGauge(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
