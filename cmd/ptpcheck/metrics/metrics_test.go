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

package metrics

import (
	"container/list"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	ptp "github.com/facebook/time/ptp/protocol"
	"github.com/facebook/time/ptp/sptp/stats"
	"github.com/facebook/time/servo"
	"github.com/stretchr/testify/require"
)

func TestObserveOffset(t *testing.T) {
	tests := []struct {
		name           string
		offsets        []float64
		observedOffset float64
		expectedMax    float64
	}{
		{
			name:           "Negative observed value becomes signed max",
			offsets:        []float64{10.0},
			observedOffset: -100.0,
			expectedMax:    -100.0,
		},
		{
			name:           "Positive observed value becomes signed max",
			offsets:        []float64{10.0, 5.0, 15.0, -90.0},
			observedOffset: 100.0,
			expectedMax:    100.0,
		},
		{
			name:           "Keeps signed value of largest-magnitude sample",
			offsets:        []float64{10.0, 5.0, -15.0},
			observedOffset: 7.0,
			expectedMax:    -15.0,
		},
		{
			name:           "Exceed max samples (60 samples)",
			offsets:        append([]float64{-1000}, repeatNumber(maxSamples, 10.0)...),
			observedOffset: -999.0,
			expectedMax:    -999.0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := &Handler{
				offsets: listify(tt.offsets),
			}
			handler.ObserveOffset(tt.observedOffset)
			require.Equal(t, tt.expectedMax, handler.maxOffset)
		})
	}
}

func TestObserveOffsetOnZeroValueHandler(t *testing.T) {
	handler := &Handler{}
	require.NotPanics(t, func() { handler.ObserveOffset(42.0) })
	require.Equal(t, 42.0, handler.maxOffset)
}

func TestServeGMStats(t *testing.T) {
	handler := &Handler{}
	server := httptest.NewServer(http.HandlerFunc(handler.serveGMStats))
	defer server.Close()

	got, err := stats.FetchStats(server.URL)
	require.NoError(t, err)
	require.Equal(t, stats.Stats{}, got)

	ingress := time.Unix(1794847000, 123)
	handler.ObserveOffset(-30)
	handler.ObserveOffset(4)
	source := ptp.ClockQuality{ClockClass: ptp.ClockClass6, ClockAccuracy: ptp.ClockAccuracyNanosecond25}
	handler.ObserveSync("/dev/ptp1", source, ingress, 4, servo.StateLocked)
	got, err = stats.FetchStats(server.URL)
	require.NoError(t, err)
	require.Equal(t, stats.Stats{{
		GMAddress:    "/dev/ptp1",
		ClockQuality: ptp.ClockQuality{ClockClass: ptp.ClockClass6, ClockAccuracy: ptp.ClockAccuracyNanosecond100},
		GMPresent:    1,
		IngressTime:  ingress.UnixNano(),
		Offset:       4,
		Selected:     true,
		ServoState:   int(servo.StateLocked),
	}}, got)

	handler.ObserveSyncError("/dev/ptp1", errors.New("no event when polling sink"))
	got, err = stats.FetchStats(server.URL)
	require.NoError(t, err)
	require.Equal(t, stats.Stats{{GMAddress: "/dev/ptp1", Error: "no event when polling sink"}}, got)
}

func TestObserveSyncQuality(t *testing.T) {
	tests := []struct {
		name     string
		source   ptp.ClockQuality
		offset   float64
		expected ptp.ClockAccuracy
	}{
		{
			name:     "Locked source rates a closely tracking sync",
			source:   ptp.ClockQuality{ClockClass: ptp.ClockClass6, ClockAccuracy: ptp.ClockAccuracyNanosecond100},
			offset:   4,
			expected: ptp.ClockAccuracyNanosecond100,
		},
		{
			name:     "Holdover source",
			source:   ptp.ClockQuality{ClockClass: ptp.ClockClass7, ClockAccuracy: ptp.ClockAccuracyMicrosecond1},
			offset:   4,
			expected: ptp.ClockAccuracyMicrosecond1,
		},
		{
			name:     "Unknown source",
			source:   ptp.ClockQuality{ClockAccuracy: ptp.ClockAccuracyUnknown},
			offset:   4,
			expected: ptp.ClockAccuracyUnknown,
		},
		{
			name:     "Tracking worse than the source",
			source:   ptp.ClockQuality{ClockClass: ptp.ClockClass6, ClockAccuracy: ptp.ClockAccuracyNanosecond100},
			offset:   -300,
			expected: ptp.ClockAccuracyMicrosecond1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := &Handler{}
			handler.ObserveOffset(tt.offset)
			handler.ObserveSync("/dev/ptp1", tt.source, time.Unix(1794847000, 0), time.Duration(tt.offset), servo.StateLocked)
			got := handler.gm.Load().ClockQuality
			require.Equal(t, tt.source.ClockClass, got.ClockClass)
			require.Equal(t, tt.expected, got.ClockAccuracy)
		})
	}
}

// repeatNumber creates a slice with the given number repeated repetitionCount times
func repeatNumber(repetitionCount int, number float64) []float64 {
	slice := make([]float64, 0, repetitionCount)
	for range repetitionCount {
		slice = append(slice, number)
	}
	return slice
}

func listify(numbers []float64) *list.List {
	list := list.List{}
	for _, number := range numbers {
		list.PushFront(number)
	}
	return &list
}
