/*
Copyright (c) Facebook, Inc. and its affiliates.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package client

import (
	"net"
	"net/http"
	"time"

	gmstats "github.com/facebook/time/ptp/sptp/stats"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/model"
	log "github.com/sirupsen/logrus"
)

// PrometheusStats serves the counters JSONStats serves on /counters to Prometheus, on /metrics; the GM
// stats on / and /ping stay, fbclock-daemon and ptpcheck read them
type PrometheusStats struct {
	*Stats
	registry *prometheus.Registry
}

var _ StatsServer = (*PrometheusStats)(nil)

// NewPrometheusStats returns a new PrometheusStats
func NewPrometheusStats() (*PrometheusStats, error) {
	stats, err := NewStats()
	if err != nil {
		return nil, err
	}
	s := &PrometheusStats{Stats: stats, registry: prometheus.NewRegistry()}
	s.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		s,
	)
	return s, nil
}

// Start runs http server and initializes maps
func (s *PrometheusStats) Start(monitoringhost string, monitoringport int, interval time.Duration, pinger Pinger) {
	s.serve(mustListen(monitoringhost, monitoringport), interval, pinger)
}

func (s *PrometheusStats) serve(l net.Listener, interval time.Duration, pinger Pinger) {
	js := JSONStats{Stats: s.Stats}
	mux := http.NewServeMux()
	// "/" only, not every path as in JSONStats: a /counters reader gets a 404, not the GM stats
	mux.HandleFunc("/{$}", js.handleRootRequest)
	mux.HandleFunc("/ping", js.pingHandler(pinger))
	// a metric that fails is logged and left out of that scrape, the rest are served
	mux.Handle("/metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{
		ErrorLog:      log.StandardLogger(),
		ErrorHandling: promhttp.ContinueOnError,
	}))
	collectAndServe(l, s.Stats, interval, mux)
}

// Describe sends nothing, which makes this an unchecked collector: keys can appear after startup
func (s *PrometheusStats) Describe(chan<- *prometheus.Desc) {}

// Collect reads the counters and the selected GM on each scrape
func (s *PrometheusStats) Collect(ch chan<- prometheus.Metric) {
	for k, v := range s.GetCounters() {
		ch <- gauge(k, float64(v))
	}
	for k, v := range selectedGM(s.GetGMStats()) {
		ch <- gauge(k, v)
	}
}

// selectedGM is what `ptpcheck stats` sends to ODS for the selected GM, and zeros when there is none
func selectedGM(gms gmstats.Stats) map[string]float64 {
	var sel gmstats.Stat
	if gm := gms.Selected(); gm != nil {
		sel = *gm
	}
	present := 0.0
	if sel.Present() {
		present = 1
	}
	return map[string]float64{
		"ptp.offset_ns":          sel.Offset,
		"ptp.mean_path_delay_ns": sel.MeanPathDelay,
		"ptp.steps_removed":      float64(sel.StepsRemoved),
		"ptp.gm_present":         present,
		"ptp.cf_rx":              float64(sel.CorrectionFieldRX),
		"ptp.cf_tx":              float64(sel.CorrectionFieldTX),
	}
}

// gauge is named after the ODS key with every character a metric name cannot have turned into _
// ("ptp.sptp.gms.total" -> "ptp_sptp_gms_total"); a key that is no name fails that metric only
func gauge(key string, v float64) prometheus.Metric {
	desc := prometheus.NewDesc(model.EscapeName(key, model.UnderscoreEscaping), key, nil, nil)
	m, err := prometheus.NewConstMetric(desc, prometheus.GaugeValue, v)
	if err != nil {
		return prometheus.NewInvalidMetric(desc, err)
	}
	return m
}
