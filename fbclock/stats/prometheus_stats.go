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

package stats

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/model"
	log "github.com/sirupsen/logrus"
)

// Counters is a source of counters, such as the fbclock synthetic
type Counters interface {
	GetCounters() map[string]int64
}

// PrometheusStats serves the counters JSONStats serves on /counters to Prometheus, on /metrics,
// named after the ODS keys: clock.w_ns -> ptp_fbclock_clock_w_ns
type PrometheusStats struct {
	Stats
	registry *prometheus.Registry
}

var _ Server = (*PrometheusStats)(nil)

// NewPrometheusStats returns a new PrometheusStats
func NewPrometheusStats() *PrometheusStats {
	s := &PrometheusStats{Stats: *NewStats(), registry: prometheus.NewRegistry()}
	s.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		gauges{prefix: "ptp.fbclock.", src: s},
	)
	return s
}

// GetCounters returns the counters JSONStats serves on /counters
func (s *PrometheusStats) GetCounters() map[string]int64 {
	return counters(s.Stats)
}

// Register adds the counters of src under their own keys, such as the fbclock synthetic
func (s *PrometheusStats) Register(src Counters) {
	s.registry.MustRegister(gauges{src: src})
}

// Start runs http server for /metrics, exiting if it cannot bind the port
func (s *PrometheusStats) Start(monitoringport int) {
	runServer(mustListen(monitoringport), s.handler())
}

func (s *PrometheusStats) handler() http.Handler {
	mux := http.NewServeMux()
	// a metric that fails is logged and left out of that scrape, the rest are served
	mux.Handle("/metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{
		ErrorLog:      log.StandardLogger(),
		ErrorHandling: promhttp.ContinueOnError,
	}))
	return mux
}

// gauges exports every counter of src as a gauge named after prefix+key with every character a metric name
// cannot have turned into _ ("ptp.fbclock.clock.w_ns" -> "ptp_fbclock_clock_w_ns"), read on each scrape
type gauges struct {
	prefix string
	src    Counters
}

// Describe sends nothing, which makes this an unchecked collector: keys can appear after startup
func (g gauges) Describe(chan<- *prometheus.Desc) {}

func (g gauges) Collect(ch chan<- prometheus.Metric) {
	for k, v := range g.src.GetCounters() {
		key := g.prefix + k
		desc := prometheus.NewDesc(model.EscapeName(key, model.UnderscoreEscaping), key, nil, nil)
		m, err := prometheus.NewConstMetric(desc, prometheus.GaugeValue, float64(v))
		if err != nil {
			// such as the empty key: the handler logs it and leaves it out of the scrape
			m = prometheus.NewInvalidMetric(desc, err)
		}
		ch <- m
	}
}
