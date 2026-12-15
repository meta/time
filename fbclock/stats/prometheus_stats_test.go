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
	"bytes"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

type testCounters struct {
	mu       sync.Mutex
	counters map[string]int64
}

func (c *testCounters) GetCounters() map[string]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.counters)
}

func (c *testCounters) set(k string, v int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counters[k] = v
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func scrape(t *testing.T, s *PrometheusStats) (string, []string) {
	t.Helper()
	w := get(t, s.handler(), "/metrics")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Content-Type"), "text/plain")
	return w.Body.String(), strings.Split(w.Body.String(), "\n")
}

func TestPrometheusStats(t *testing.T) {
	s := NewPrometheusStats()
	s.SetCounter("data_error", 7)
	s.SetCounter("path_delay_ns.60.abs_max", -1500)
	s.Register(&testCounters{counters: map[string]int64{"ntp.fbclock_synthetic.api.wou_ns": 7}})

	body, lines := scrape(t, s)
	for _, want := range []string{
		"# HELP ptp_fbclock_clock_data_error ptp.fbclock.clock.data_error",
		"# TYPE ptp_fbclock_clock_data_error gauge",
		"ptp_fbclock_clock_data_error 7",
		"ptp_fbclock_clock_path_delay_ns_60_abs_max -1500",
		"ntp_fbclock_synthetic_api_wou_ns 7",
	} {
		require.Contains(t, lines, want)
	}
	require.Contains(t, body, "\nptp_fbclock_go_runtime_num_goroutines ")
	require.Contains(t, body, "\ngo_goroutines ")
	require.Contains(t, body, "\nprocess_resident_memory_bytes ")
}

// It replaces the JSON: /metrics only
func TestPrometheusStatsRoutes(t *testing.T) {
	h := NewPrometheusStats().handler()
	for path, want := range map[string]int{
		"/metrics":  http.StatusOK,
		"/stats":    http.StatusNotFound,
		"/counters": http.StatusNotFound,
		"/":         http.StatusNotFound,
	} {
		require.Equal(t, want, get(t, h, path).Code, path)
	}
}

func TestPrometheusStatsReadsOnEachScrape(t *testing.T) {
	s := NewPrometheusStats()
	src := &testCounters{counters: map[string]int64{"a": 1}}
	s.Register(src)
	_, lines := scrape(t, s)
	require.Contains(t, lines, "a 1")
	require.NotContains(t, lines, "b 2")
	require.NotContains(t, lines, "ptp_fbclock_clock_w_ns 120")

	src.set("a", 3)
	src.set("b", 2)
	s.SetCounter("w_ns", 120)
	_, lines = scrape(t, s)
	require.Contains(t, lines, "a 3")
	require.Contains(t, lines, "b 2")
	require.Contains(t, lines, "ptp_fbclock_clock_w_ns 120")
}

// Two keys with one metric name, or a key that is no metric name: the scrape logs it and serves the rest
func TestPrometheusStatsLogsCollectionErrors(t *testing.T) {
	for name, counters := range map[string]map[string]int64{
		"clash":   {"a.b": 1, "a_b": 2, "c": 3},
		"invalid": {"": 1, "c": 3},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })

			s := NewPrometheusStats()
			s.Register(&testCounters{counters: counters})
			_, lines := scrape(t, s)
			require.Contains(t, lines, "c 3")
			require.NotEmpty(t, buf.String())
		})
	}
}
