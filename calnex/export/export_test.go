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

package export

import (
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facebook/time/calnex/api"
	"github.com/facebook/time/calnex/calnextest"
	"github.com/facebook/time/calnex/config"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
)

// sampleMeasurements is a /api/fetch/meta response, its targets are ignored
const sampleMeasurements = `{
	"data": {
		"C": {
			"data": [{"timestamp": 1704067200.5, "value": -2.5e-8}],
			"info": {"channel": "C", "protocol": "PPS", "target": ""}
		},
		"VP1": {
			"data": [{"timestamp": 1704067201.5, "value": -3.5e-8}],
			"info": {"channel": "VP1", "protocol": "NTP", "target": "time01.example.net"}
		},
		"VP17": {
			"data": [],
			"info": {"channel": "VP17", "protocol": "PTP", "target": "fd00::3"}
		},
		"keys": ["C", "VP1", "VP17"]
	}
}`

// perChannelCalnex measures A (PPS) and VP1 (NTP) for the per channel export
var perChannelCalnex = map[string]string{
	"/api/getsettings":                                  "[measure]\nch0\\used=Yes\nch0\\installed=1\nch9\\used=Yes\nch9\\installed=1",
	"/api/get/measure/ch0/signal_type":                  "measure/ch0/signal_type=1 PPS",
	"/api/get/measure/ch9/ptp_synce/mode/probe_type":    "measure/ch9/ptp_synce/mode/probe_type=2",
	"/api/get/measure/ch0/server_ip":                    "ch0/server_ip=fd00::1",
	"/api/get/measure/ch9/ptp_synce/ntp/server_ip_ipv6": "measure/ch9/ptp_synce/ntp/server_ip_ipv6=fd00::2",
	"/api/getdata":                                      "1704067200.500000,-000.000000025",
}

type writer struct {
	data []string
}

func (w *writer) Close() error {
	return nil
}

func (w *writer) Write(p []byte) (int, error) {
	w.data = append(w.data, string(p))
	return len(p), nil
}

func TestExport(t *testing.T) {
	w := &writer{}
	l := JSONLogger{Out: w}

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "getsettings") {
			// FetchUsedChannels
			fmt.Fprintln(w, "[measure]\nch0\\used=Yes\nch0\\installed=1\nch1\\used=No\nch1\\installed=0\nch9\\used=Yes\nch9\\installed=1\nch10\\used=No\nch10\\installed=1")
		} else if strings.Contains(r.URL.Path, "ch0/signal_type") {
			// FetchChannelProbe PPS
			fmt.Fprintln(w, "measure/ch0/signal_type=1 PPS")
		} else if strings.Contains(r.URL.Path, "ch9/ptp_synce/mode/probe_type") {
			// FetchChannelProbe NTP
			fmt.Fprintln(w, "measure/ch9/ptp_synce/mode/probe_type=2")
		} else if strings.Contains(r.URL.Path, "ch0/server_ip") {
			// FetchChannelTarget PPS
			fmt.Fprintln(w, "ch0/server_ip=127.0.0.1")
		} else if strings.Contains(r.URL.Path, "measure/ch9/ptp_synce/ntp/server_ip") {
			// FetchChannelTarget NTP
			fmt.Fprintln(w, "measure/ch9/ptp_synce/ntp/server_ip=127.0.0.1")
		} else if r.URL.Query().Get("channel") == "A" {
			// FetchCsv PPS
			fmt.Fprintln(w, "1607961193.773740,-000.000000250501")
		} else if r.URL.Query().Get("channel") == "VP1" {
			// FetchCsv NTP
			fmt.Fprintln(w, "1607961194.773740,-000.000000250504")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	expected := []string{
		fmt.Sprintf("{\"double\":{\"value\":-2.50504e-7},\"int\":{\"time\":1607961194},\"normal\":{\"channel\":\"VP1\",\"target\":\"127.0.0.1\",\"protocol\":\"NTP\",\"source\":\"%s\"}}\n", parsed.Host),
		fmt.Sprintf("{\"double\":{\"value\":-2.50501e-7},\"int\":{\"time\":1607961193},\"normal\":{\"channel\":\"A\",\"target\":\"127.0.0.1\",\"protocol\":\"PPS\",\"source\":\"%s\"}}\n", parsed.Host),
	}
	err = Export(parsed.Host, true, true, []api.Channel{}, l)
	require.NoError(t, err)
	require.ElementsMatch(t, expected, w.data)
}

func TestExportSingleColumnChannel(t *testing.T) {
	w := &writer{}
	l := JSONLogger{Out: w}

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "getsettings") {
			// FetchUsedChannels
			fmt.Fprintln(w, "[measure]\nch0\\used=Yes\nch0\\installed=1\nch1\\used=No\nch1\\installed=0\nch9\\used=Yes\nch9\\installed=1\nch10\\used=No\nch10\\installed=1")
		} else if strings.Contains(r.URL.Path, "ch0/signal_type") {
			// FetchChannelProbe PPS
			fmt.Fprintln(w, "measure/ch0/signal_type=1 PPS")
		} else if strings.Contains(r.URL.Path, "ch9/ptp_synce/mode/probe_type") {
			// FetchChannelProbe NTP
			fmt.Fprintln(w, "measure/ch9/ptp_synce/mode/probe_type=2")
		} else if strings.Contains(r.URL.Path, "ch0/server_ip") {
			// FetchChannelTarget PPS
			fmt.Fprintln(w, "ch0/server_ip=127.0.0.1")
		} else if strings.Contains(r.URL.Path, "measure/ch9/ptp_synce/ntp/server_ip") {
			// FetchChannelTarget NTP
			fmt.Fprintln(w, "measure/ch9/ptp_synce/ntp/server_ip=127.0.0.1")
		} else if r.URL.Query().Get("channel") == "A" {
			// FetchCsv returning timestamps with no value column
			fmt.Fprintln(w, "1607961193.773740\n1607961195.773740")
		} else if r.URL.Query().Get("channel") == "VP1" {
			// FetchCsv NTP
			fmt.Fprintln(w, "1607961194.773740,-000.000000250504")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	expected := []string{
		fmt.Sprintf("{\"double\":{\"value\":-2.50504e-7},\"int\":{\"time\":1607961194},\"normal\":{\"channel\":\"VP1\",\"target\":\"127.0.0.1\",\"protocol\":\"NTP\",\"source\":\"%s\"}}\n", parsed.Host),
	}

	err := Export(parsed.Host, true, true, []api.Channel{}, l)
	require.NoError(t, err)
	require.ElementsMatch(t, expected, w.data)
}

func TestExportFail(t *testing.T) {
	err := Export("localhost", true, true, []api.Channel{}, nil)
	require.ErrorIs(t, errNoUsedChannels, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "getsettings") {
			// FetchUsedChannels
			fmt.Fprintln(w, "[measure]\nch0\\used=Yes\nch0\\installed=1\nch1\\used=No\nch1\\installed=0\nch9\\used=Yes\nch9\\installed=1\nch10\\used=No\nch10\\installed=1")
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err2 := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err2)
	calnexAPI.Client = ts.Client()

	err = Export(parsed.Host, true, true, []api.Channel{api.ChannelONE}, nil)
	require.ErrorIs(t, errNoTarget, err)

	err = Export("1.2.3.4", true, true, []api.Channel{api.ChannelONE}, nil)
	require.Error(t, err)
	require.True(t, isHardFailure(err), "error should be hard failure")
}

func TestIsHardFailure(t *testing.T) {
	var err error
	require.False(t, isHardFailure(err), "hardFailure should be false for nil error")

	err = errNoTarget
	require.False(t, isHardFailure(err), "irrelevant issue is not a hard failure")

	err = &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{}, Addr: &net.TCPAddr{}, Err: os.ErrDeadlineExceeded}
	require.True(t, isHardFailure(err), "dial timeout is a hard failure")
}

// recorder keeps the exported entries.
type recorder struct {
	entries []*Entry
}

func (r *recorder) PrintEntry(e *Entry) {
	r.entries = append(r.entries, e)
}

// targets maps each exported channel to its target
func (r *recorder) targets() map[string]string {
	targets := make(map[string]string, len(r.entries))
	for _, e := range r.entries {
		targets[e.Normal.Channel] = e.Normal.Target
	}
	return targets
}

func TestWithConfigUsesConfiguredTarget(t *testing.T) {
	// VP17 has no samples
	measure := map[api.Channel]config.MeasureConfig{
		api.ChannelC:    {Target: "fd00::1", Probe: api.ProbePPS},
		api.ChannelVP1:  {Target: "fd00::2", Probe: api.ProbeNTP},
		api.ChannelVP17: {Target: "fd00::3", Probe: api.ProbePTP},
	}
	host := calnextest.Device(t, map[string]string{"/api/fetch/meta": sampleMeasurements})
	l := &recorder{}

	require.NoError(t, WithConfig(host, true, false, measure, l))
	require.Equal(t, []*Entry{
		{
			Float:  &FloatData{Value: -2.5e-8},
			Int:    &IntData{Time: 1704067200},
			Normal: &NormalData{Channel: "C", Target: "fd00::1", Protocol: "PPS", Source: host},
		},
		{
			Float:  &FloatData{Value: -3.5e-8},
			Int:    &IntData{Time: 1704067201},
			Normal: &NormalData{Channel: "VP1", Target: "fd00::2", Protocol: "NTP", Source: host},
		},
	}, l.entries)
}

func TestWithConfigWarnsForUnreportedChannel(t *testing.T) {
	// VP2 is missing, VP17 is reported without samples
	measure := map[api.Channel]config.MeasureConfig{
		api.ChannelC:    {Target: "fd00::1", Probe: api.ProbePPS},
		api.ChannelVP1:  {Target: "fd00::2", Probe: api.ProbeNTP},
		api.ChannelVP2:  {Target: "fd00::4", Probe: api.ProbeNTP},
		api.ChannelVP17: {Target: "fd00::3", Probe: api.ProbePTP},
	}
	host := calnextest.Device(t, map[string]string{"/api/fetch/meta": sampleMeasurements})
	l := &recorder{}

	hooks := log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(hooks) })
	logs := logtest.NewGlobal()

	require.NoError(t, WithConfig(host, true, false, measure, l))
	require.Equal(t, map[string]string{"C": "fd00::1", "VP1": "fd00::2"}, l.targets())
	require.Len(t, logs.AllEntries(), 1)
	require.Equal(t, log.WarnLevel, logs.LastEntry().Level)
	require.Contains(t, logs.LastEntry().Message, "channel VP2")
}

func TestWithConfigChannelNotInConfig(t *testing.T) {
	measure := map[api.Channel]config.MeasureConfig{
		api.ChannelC: {Target: "fd00::1", Probe: api.ProbePPS},
	}
	host := calnextest.Device(t, map[string]string{"/api/fetch/meta": sampleMeasurements})
	l := &recorder{}

	err := WithConfig(host, true, false, measure, l)
	require.ErrorContains(t, err, "channel VP1 is not in the config")
	require.Equal(t, map[string]string{"C": "fd00::1", "VP1": ""}, l.targets())
}

func TestWithConfigProbeMismatch(t *testing.T) {
	// The device measures VP1 with NTP
	measure := map[api.Channel]config.MeasureConfig{
		api.ChannelC:   {Target: "fd00::1", Probe: api.ProbePPS},
		api.ChannelVP1: {Target: "fd00::2", Probe: api.ProbePTP},
	}
	host := calnextest.Device(t, map[string]string{"/api/fetch/meta": sampleMeasurements})
	l := &recorder{}

	err := WithConfig(host, true, false, measure, l)
	require.ErrorContains(t, err, "channel VP1 is configured for PTP but measures NTP")
	require.Equal(t, map[string]string{"C": "fd00::1", "VP1": ""}, l.targets())
}

func TestWithConfigUsesPerChannel(t *testing.T) {
	// The device also measures VP1, only a missing config exports it
	onlyA := map[api.Channel]config.MeasureConfig{
		api.ChannelA: {Target: "fd00::1", Probe: api.ProbePPS},
	}
	// The bypass cases serve the single request, so calling it changes the entries
	calnex := maps.Clone(perChannelCalnex)
	calnex["/api/fetch/meta"] = sampleMeasurements

	tests := []struct {
		name        string
		measure     map[api.Channel]config.MeasureConfig
		allData     bool
		wantTargets map[string]string
	}{
		{
			name:        "no config",
			wantTargets: map[string]string{"A": "fd00::1", "VP1": "fd00::2"},
		},
		{
			name:        "the whole buffer",
			measure:     onlyA,
			allData:     true,
			wantTargets: map[string]string{"A": "fd00::1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := &recorder{}
			require.NoError(t, WithConfig(calnextest.Device(t, calnex), true, tt.allData, tt.measure, l))
			require.Equal(t, tt.wantTargets, l.targets())
		})
	}
}

func TestWithConfigNoActiveChannels(t *testing.T) {
	measure := map[api.Channel]config.MeasureConfig{api.ChannelC: {Target: "fd00::1", Probe: api.ProbePPS}}
	host := calnextest.Device(t, map[string]string{"/api/fetch/meta": `{"data": {"keys": []}}`})
	l := &recorder{}

	require.ErrorContains(t, WithConfig(host, true, false, measure, l), "device reports no active channels")
	require.Empty(t, l.entries)
}
