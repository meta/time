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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gmstats "github.com/facebook/time/ptp/sptp/stats"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
)

// /metrics instead of /counters; the GM stats on / stay
func TestPrometheusStatsServe(t *testing.T) {
	l, port := testListener(t, "::1")
	stats, err := NewPrometheusStats()
	require.NoError(t, err)
	stats.SetGmsTotal(3)
	stats.SetGMStats(&gmstats.Stat{GMAddress: "fd00::2", Offset: 900})
	stats.SetGMStats(&gmstats.Stat{
		GMAddress: "fd00::1", Selected: true, GMPresent: 1, Offset: -12.5, MeanPathDelay: 2000.75,
		StepsRemoved: 1, CorrectionFieldRX: 7, CorrectionFieldTX: 8,
	})
	go stats.serve(l, time.Minute, nil)

	var body string
	scrape := func() bool {
		resp, err := httpGet(t, fmt.Sprintf("http://[::1]:%d/metrics", port))
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		body = string(b)
		return err == nil && resp.StatusCode == http.StatusOK
	}
	require.Eventually(t, scrape, 5*time.Second, 10*time.Millisecond)
	lines := strings.Split(body, "\n")
	for _, want := range []string{
		"# HELP ptp_sptp_gms_total ptp.sptp.gms.total",
		"# TYPE ptp_sptp_gms_total gauge",
		"ptp_sptp_gms_total 3",
		"# HELP ptp_offset_ns ptp.offset_ns",
		"ptp_offset_ns -12.5",
		"ptp_mean_path_delay_ns 2000.75",
		"ptp_steps_removed 1",
		"ptp_gm_present 1",
		"ptp_cf_rx 7",
		"ptp_cf_tx 8",
	} {
		require.Contains(t, lines, want)
	}
	require.Contains(t, body, "\ngo_goroutines ")

	// each scrape reads the counters afresh
	stats.SetGmsTotal(4)
	require.True(t, scrape())
	require.Contains(t, strings.Split(body, "\n"), "ptp_sptp_gms_total 4")

	resp, err := httpGet(t, fmt.Sprintf("http://[::1]:%d/", port))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, applicationJSON, resp.Header.Get(contentType))
	var gms []map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&gms))

	resp, err = httpGet(t, fmt.Sprintf("http://[::1]:%d/counters", port))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusNotFound, resp.StatusCode)

	// /ping is served, unavailable without a pinger
	resp, err = httpGet(t, fmt.Sprintf("http://[::1]:%d/ping", port))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
}

// No selected GM: zeros, with gm_present 0, as `ptpcheck stats` sends them
func TestSelectedGMNone(t *testing.T) {
	require.Equal(t, map[string]float64{
		"ptp.offset_ns":          0,
		"ptp.mean_path_delay_ns": 0,
		"ptp.steps_removed":      0,
		"ptp.gm_present":         0,
		"ptp.cf_rx":              0,
		"ptp.cf_tx":              0,
	}, selectedGM(gmstats.Stats{{GMAddress: "fd00::2", GMPresent: 1, Offset: 900}}))
}

// A key that is no metric name fails that metric only, instead of panicking the daemon
func TestGaugeInvalidName(t *testing.T) {
	require.Error(t, gauge("", 1).Write(&dto.Metric{}))
	var m dto.Metric
	require.NoError(t, gauge("ptp.sptp.gms.total", 3).Write(&m))
	require.Equal(t, 3.0, m.GetGauge().GetValue())
}
