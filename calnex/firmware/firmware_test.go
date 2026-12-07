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
	"testing"
	"time"

	"github.com/facebook/time/calnex/api"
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
