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

package firmware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/facebook/time/calnex/api"
	"github.com/facebook/time/calnex/calnextest"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestFirmware(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "calnex")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	filepath := path.Join(dir, "sentinel_fw_v2.13.1.0.5583D-20210924.tar")
	f, err := os.Create(filepath)
	require.NoError(t, err)
	require.NotNil(t, f)
	f.Close()

	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "version") {
			// FetchVersion
			fmt.Fprintln(w, "{ \"firmware\": \"2.11.1.0.5583D-20210924\" }")
		} else if strings.Contains(r.URL.Path, "getstatus") {
			// FetchStatus
			fmt.Fprintln(w, "{\n\"referenceReady\": true,\n\"modulesReady\": true,\n\"measurementActive\": true\n}")
		} else if strings.Contains(r.URL.Path, "stopmeasurement") {
			// StopMeasure
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "updatefirmware") {
			// PushVersion
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "instrument/status") {
			fmt.Fprintln(w, "{\"Channels\":{\"1\":{\"Progress\":-1,\"Slot\":\"1\",\"State\":\"Ready\",\"Type\":\"10G Packet Module (V2)\"},\"2\":{\"Progress\":-1,\"Slot\":\"1\",\"State\":\"Ready\",\"Type\":\"10G Packet Module (V2)\"},\"C\":{\"Progress\":-1,\"Slot\":\"C\",\"State\":\"Ready\",\"Type\":\"Clock Module\"},\"D\":{\"Progress\":-1,\"Slot\":\"C\",\"State\":\"Ready\",\"Type\":\"Clock Module\"}},\"Modules\":{\"1\":{\"Channels\":[\"1\",\"2\"],\"Progress\":-1,\"State\":\"Ready\",\"Type\":\"Packet Module (V2)\"},\"C\":{\"Channels\":[\"C\",\"D\"],\"Progress\":-1,\"State\":\"Ready\",\"Type\":\"Clock Module\"}}}")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	up := CalnexUpgrader{}
	started, err := up.Firmware(parsed.Host, true, fw, false, false)
	require.NoError(t, err)
	require.False(t, started, "a dry run starts nothing")

	started, err = up.Firmware(parsed.Host, true, fw, true, false)
	require.NoError(t, err)
	require.True(t, started)
}

func TestShouldUpgradeVersionWithoutRevision(t *testing.T) {
	dir := t.TempDir()
	filepath := path.Join(dir, "sentinel_fw_v2.13.1.0.5583D-20210924.tar")
	f, err := os.Create(filepath)
	require.NoError(t, err)
	f.Close()

	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "{ \"firmware\": \"5583D-20210924\" }")
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	up := CalnexUpgrader{}
	shouldUpgrade, err := up.ShouldUpgrade(parsed.Host, calnexAPI, fw, false)
	require.EqualError(t, err, fmt.Sprintf(`%s: firmware version "5583D-20210924" has no hardware revision prefix`, parsed.Host))
	require.False(t, shouldUpgrade)
}

func TestFirmwareForce(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "calnex")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	filepath := path.Join(dir, "sentinel_fw_v2.13.1.0.5583D-20210924.tar")
	f, err := os.Create(filepath)
	require.NoError(t, err)
	require.NotNil(t, f)
	f.Close()

	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "version") {
			// FetchVersion
			fmt.Fprintln(w, "{ \"firmware\": \"2.13.1.0.5583D-20210924\" }")
		} else if strings.Contains(r.URL.Path, "getstatus") {
			// FetchStatus
			fmt.Fprintln(w, "{\n\"referenceReady\": true,\n\"modulesReady\": true,\n\"measurementActive\": true\n}")
		} else if strings.Contains(r.URL.Path, "stopmeasurement") {
			// StopMeasure
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "updatefirmware") {
			// PushVersion
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "instrument/status") {
			fmt.Fprintln(w, "{\"Channels\":{\"1\":{\"Progress\":-1,\"Slot\":\"1\",\"State\":\"Ready\",\"Type\":\"10G Packet Module (V2)\"},\"2\":{\"Progress\":-1,\"Slot\":\"1\",\"State\":\"Ready\",\"Type\":\"10G Packet Module (V2)\"},\"C\":{\"Progress\":-1,\"Slot\":\"C\",\"State\":\"Ready\",\"Type\":\"Clock Module\"},\"D\":{\"Progress\":-1,\"Slot\":\"C\",\"State\":\"Ready\",\"Type\":\"Clock Module\"}},\"Modules\":{\"1\":{\"Channels\":[\"1\",\"2\"],\"Progress\":-1,\"State\":\"Ready\",\"Type\":\"Packet Module (V2)\"},\"C\":{\"Channels\":[\"C\",\"D\"],\"Progress\":-1,\"State\":\"Ready\",\"Type\":\"Clock Module\"}}}")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	up := CalnexUpgrader{}
	started, err := up.Firmware(parsed.Host, true, fw, true, true)
	require.NoError(t, err)
	require.True(t, started)
}

func TestFirmwareInProgress(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "calnex")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	filepath := path.Join(dir, "sentinel_fw_v2.13.1.0.5583D-20210924.tar")
	f, err := os.Create(filepath)
	require.NoError(t, err)
	require.NotNil(t, f)
	f.Close()

	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "version") {
			// FetchVersion
			fmt.Fprintln(w, "{ \"firmware\": \"2.13.1.0.5583D-20210924\" }")
		} else if strings.Contains(r.URL.Path, "getstatus") {
			// FetchStatus
			fmt.Fprintln(w, "{\n\"referenceReady\": true,\n\"modulesReady\": true,\n\"measurementActive\": true\n}")
		} else if strings.Contains(r.URL.Path, "stopmeasurement") {
			// StopMeasure
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "updatefirmware") {
			// PushVersion
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "instrument/status") {
			fmt.Fprintln(w, "{\"Channels\":{\"1\":{\"Progress\":42,\"Slot\":\"1\",\"State\":\"Ready\",\"Type\":\"10G Packet Module (V2)\"},\"2\":{\"Progress\":42,\"Slot\":\"1\",\"State\":\"Ready\",\"Type\":\"10G Packet Module (V2)\"},\"C\":{\"Progress\":42,\"Slot\":\"C\",\"State\":\"Ready\",\"Type\":\"Clock Module\"},\"D\":{\"Progress\":42,\"Slot\":\"C\",\"State\":\"Ready\",\"Type\":\"Clock Module\"}},\"Modules\":{\"1\":{\"Channels\":[\"1\",\"2\"],\"Progress\":42,\"State\":\"Ready\",\"Type\":\"Packet Module (V2)\"},\"C\":{\"Channels\":[\"C\",\"D\"],\"Progress\":42,\"State\":\"Ready\",\"Type\":\"Clock Module\"}}}")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	up := CalnexUpgrader{}
	started, err := up.Firmware(parsed.Host, true, fw, true, false)
	require.NoError(t, err)
	require.False(t, started)
}

func TestFirmwareInstrumentStatus(t *testing.T) {
	const (
		current = "2.25.1.0.10247-20261215"
		old     = "2.25.0.0.10222-20260713"
	)
	filepath := path.Join(t.TempDir(), "calnex_combined_fw_R25.1.0.tar")
	require.NoError(t, os.WriteFile(filepath, nil, 0600))
	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	for _, tc := range []struct {
		name string
		// instrument status body, empty for a 503
		status           string
		firmware         string
		force            bool
		wantStarted      bool
		wantErr          bool
		wantErrIs        error
		wantVersionReads int32
		wantPushes       int32
	}{
		{
			name:     "upgrade in progress with force",
			status:   `{"Channels":{"1":{"Progress":42,"State":"DownloadingNewVersion"}}}`,
			firmware: current,
			force:    true,
		},
		{
			name:     "module download starting with old firmware",
			status:   `{"Channels":{"1":{"Progress":-1,"State":"InitiatingDownload"}}}`,
			firmware: old,
		},
		{
			name:     "module installing with force",
			status:   `{"Channels":{"1":{"Progress":-1,"State":"InstallingNewVersion"}}}`,
			firmware: current,
			force:    true,
		},
		{
			name:     "module installing without progress with force",
			status:   `{"Channels":{"1":{"State":"InstallingNewVersion"}}}`,
			firmware: current,
			force:    true,
		},
		{
			name:     "module installing with null progress with force",
			status:   `{"Channels":{"1":{"Progress":null,"State":"InstallingNewVersion"}}}`,
			firmware: current,
			force:    true,
		},
		{
			name:     "module installing at 0% with force",
			status:   `{"Channels":{"1":{"Progress":0,"State":"InstallingNewVersion"}}}`,
			firmware: current,
			force:    true,
		},
		{
			name:     "module requesting settings with force",
			status:   `{"Channels":{"1":{"Progress":-1,"State":"RequestSettings"}}}`,
			firmware: current,
			force:    true,
		},
		{
			name:             "waiting for time of day with old firmware",
			status:           `{"Channels":{"1":{"Progress":-1,"State":"WaitForTimeOfDay"}}}`,
			firmware:         old,
			wantStarted:      true,
			wantVersionReads: 1,
			wantPushes:       1,
		},
		{
			name:             "waiting for link up with force",
			status:           `{"Channels":{"1":{"Progress":-1,"State":"WaitingForLinkUp"}}}`,
			firmware:         current,
			force:            true,
			wantStarted:      true,
			wantVersionReads: 1,
			wantPushes:       1,
		},
		{
			name:             "upgrade finished with current firmware",
			status:           `{"Channels":{"1":{"Progress":-1,"State":"ReadyForMeasurement"}}}`,
			firmware:         current,
			wantVersionReads: 1,
		},
		{
			name:     "status unavailable with force",
			firmware: old,
			force:    true,
			wantErr:  true,
		},
		{
			name:             "recovery mode with current firmware",
			status:           `{"Channels":null,"Modules":null,"isRecoveryMode":true}`,
			firmware:         current,
			wantErr:          true,
			wantErrIs:        ErrRecoveryMode,
			wantVersionReads: 1,
		},
		{
			name:             "idle with old firmware",
			status:           `{"Channels":{"1":{"Progress":-1,"State":"Measuring"}}}`,
			firmware:         old,
			wantStarted:      true,
			wantVersionReads: 1,
			wantPushes:       1,
		},
		{
			name:             "no channel 1 with force",
			status:           `{"Channels":{"C":{"Progress":-1,"State":"ReadyForMeasurement"}}}`,
			firmware:         old,
			force:            true,
			wantStarted:      true,
			wantVersionReads: 1,
			wantPushes:       1,
		},
		{
			name:             "fault without progress with force",
			status:           `{"Channels":{"1":{"State":"Fault"}}}`,
			firmware:         old,
			force:            true,
			wantStarted:      true,
			wantVersionReads: 1,
			wantPushes:       1,
		},
		{
			name:             "fault with null progress with force",
			status:           `{"Channels":{"1":{"Progress":null,"State":"Fault"}}}`,
			firmware:         old,
			force:            true,
			wantStarted:      true,
			wantVersionReads: 1,
			wantPushes:       1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			device := calnextest.Handler(map[string]string{
				"/api/instrument/status": tc.status,
				"/api/version":           fmt.Sprintf(`{"firmware":%q}`, tc.firmware),
				"/api/getstatus":         `{"measurementActive":false}`,
				"/api/updatefirmware":    `{"result":true}`,
			})
			var statusReads, versionReads, pushes atomic.Int32
			ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/instrument/status":
					statusReads.Add(1)
					if tc.status == "" {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
				case "/api/version":
					versionReads.Add(1)
				case "/api/updatefirmware":
					pushes.Add(1)
				}
				device(w, r)
			}))
			defer ts.Close()
			host := ts.Listener.Addr().String()

			started, err := CalnexUpgrader{}.Firmware(host, true, fw, true, tc.force)
			require.Equal(t, tc.wantErr, err != nil, "error: %v", err)
			if tc.wantErrIs != nil {
				require.ErrorIs(t, err, tc.wantErrIs)
			}
			require.Equal(t, tc.wantStarted, started)
			require.Equal(t, int32(1), statusReads.Load())
			require.Equal(t, tc.wantVersionReads, versionReads.Load())
			require.Equal(t, tc.wantPushes, pushes.Load())
		})
	}
}

func TestInProgress(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		want   bool
	}{
		{
			name:   "module downloading",
			status: `{"Channels":{"1":{"Progress":42,"State":"DownloadingNewVersion"}}}`,
			want:   true,
		},
		{
			name:   "waiting for link up without progress",
			status: `{"Channels":{"1":{"Progress":-1,"State":"WaitingForLinkUp"}}}`,
		},
		{
			name:   "module restarting without progress",
			status: `{"Channels":{"1":{"Progress":-1,"State":"ApplyingSettings"}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewTLSServer(calnextest.Handler(map[string]string{"/api/instrument/status": tc.status}))
			defer ts.Close()
			host := ts.Listener.Addr().String()
			calnexAPI, err := api.NewAPI(host, true, time.Second)
			require.NoError(t, err)

			inProgress, err := CalnexUpgrader{}.InProgress(host, calnexAPI)
			require.NoError(t, err)
			require.Equal(t, tc.want, inProgress)
		})
	}
}

func TestParallelFirmwareUpgrade(t *testing.T) {
	// Should call Firmware once per device, report the devices it started and the errors of those that failed
	mockUpgrader := new(MockCalnexUpgrader)
	mockUpgrader.On("Firmware", "device2", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Times(1)
	mockUpgrader.On("Firmware", "device1", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Times(1)
	mockUpgrader.On("Firmware", "current", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Times(1)
	mockUpgrader.On("Firmware", "deviceError", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, fmt.Errorf("error")).Times(1)

	started, errors := ParallelFirmwareUpgrade([]string{"device2", "current", "device1", "deviceError"}, true, nil, mockUpgrader, true, false)

	mockUpgrader.AssertNumberOfCalls(t, "Firmware", 4)
	require.Equal(t, []string{"device1", "device2"}, started)
	require.Len(t, errors, 1)
	require.Equal(t, "error", errors["deviceError"].Error())
}

func TestParallelFirmwareUpgradeNoDevices(t *testing.T) {
	mockUpgrader := new(MockCalnexUpgrader)

	started, errors := ParallelFirmwareUpgrade([]string{}, true, nil, mockUpgrader, true, false)

	mockUpgrader.AssertNumberOfCalls(t, "Firmware", 0)
	require.Empty(t, started)
	require.Empty(t, errors)
}

func TestRecoveryMode(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "calnex")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	filepath := path.Join(dir, "sentinel_fw_v2.13.1.0.5583D-20210924.tar")
	f, err := os.Create(filepath)
	require.NoError(t, err)
	require.NotNil(t, f)
	f.Close()

	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "version") {
			// FetchVersion
			fmt.Fprintln(w, "{ \"firmware\": \"2.11.1.0.5583D-20210924\" }")
		} else if strings.Contains(r.URL.Path, "getstatus") {
			// FetchStatus
			fmt.Fprintln(w, "{\n\"referenceReady\": false,\n\"modulesReady\": false,\n\"measurementActive\": false\n}")
		} else if strings.Contains(r.URL.Path, "stopmeasurement") {
			// StopMeasure
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "updatefirmware") {
			// PushVersion
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "instrument/status") {
			fmt.Fprintln(w, "{\"Channels\": null, \"Modules\": null, \"isRecoveryMode\": true}")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	up := CalnexUpgrader{}
	started, err := up.Firmware(parsed.Host, true, fw, true, false)
	require.NoError(t, err)
	require.True(t, started, "recovery mode doesn't stop an upgrade of old firmware")
}

func TestInternalError(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "calnex")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	filepath := path.Join(dir, "sentinel_fw_v2.13.1.0.5583D-20210924.tar")
	f, err := os.Create(filepath)
	require.NoError(t, err)
	require.NotNil(t, f)
	f.Close()

	fw, err := NewOSSFW(filepath)
	require.NoError(t, err)

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		if strings.Contains(r.URL.Path, "version") {
			// FetchVersion
			fmt.Fprintln(w, "{ \"firmware\": \"2.11.1.0.5583D-20210924\" }")
		} else if strings.Contains(r.URL.Path, "getstatus") {
			// FetchStatus
			fmt.Fprintln(w, "{\n\"referenceReady\": false,\n\"modulesReady\": false,\n\"measurementActive\": false\n}")
		} else if strings.Contains(r.URL.Path, "stopmeasurement") {
			// StopMeasure
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "reboot") {
			// Reboot
			fmt.Fprintln(w, "{\n\"result\": true\n}")
		} else if strings.Contains(r.URL.Path, "updatefirmware") {
			// PushVersion
			w.WriteHeader(http.StatusInternalServerError)
		} else if strings.Contains(r.URL.Path, "instrument/status") {
			fmt.Fprintln(w, "{\"Channels\": null, \"Modules\": null, \"isRecoveryMode\": true}")
		}
	}))
	defer ts.Close()

	parsed, _ := url.Parse(ts.URL)
	calnexAPI, err := api.NewAPI(parsed.Host, true, time.Second)
	require.NoError(t, err)
	calnexAPI.Client = ts.Client()

	up := CalnexUpgrader{}
	started, err := up.Firmware(parsed.Host, true, fw, true, false)
	require.Equal(t, api.ErrInternalError, err)
	require.False(t, started)
}
