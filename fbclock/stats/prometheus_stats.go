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
	"fmt"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/model"
	log "github.com/sirupsen/logrus"
)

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
		s,
	)
	return s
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

// Describe sends nothing, which makes this an unchecked collector: keys can appear after startup
func (s *PrometheusStats) Describe(chan<- *prometheus.Desc) {}

// Collect reads the counters on each scrape, each a gauge named after its key with every character a metric
// name cannot have turned into _
func (s *PrometheusStats) Collect(ch chan<- prometheus.Metric) {
	for k, v := range counters(s.Stats) {
		key := fmt.Sprintf("ptp.fbclock.%s", k)
		desc := prometheus.NewDesc(model.EscapeName(key, model.UnderscoreEscaping), key, nil, nil)
		m, err := prometheus.NewConstMetric(desc, prometheus.GaugeValue, float64(v))
		if err != nil {
			m = prometheus.NewInvalidMetric(desc, err)
		}
		ch <- m
	}
}
