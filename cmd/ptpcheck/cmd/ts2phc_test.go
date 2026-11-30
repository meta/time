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

package cmd

import (
	"net"
	"testing"
	"time"

	ptp "github.com/facebook/time/ptp/protocol"
	"github.com/stretchr/testify/require"
)

// fakeOscillatord answers one monitoring request with reply, as oscillatord does
func fakeOscillatord(t *testing.T, reply string) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if _, err := conn.Read(make([]byte, 2)); err == nil {
			_, _ = conn.Write([]byte(reply))
		}
	}()
	return ln.Addr().String()
}

func TestTimeCardQuality(t *testing.T) {
	locked := fakeOscillatord(t, `{"gnss": {"time_accuracy": 70}, "clock": {"class": "Lock", "offset": -40}}`)
	require.Equal(t, ptp.ClockQuality{ClockClass: ptp.ClockClass6, ClockAccuracy: ptp.ClockAccuracyNanosecond250}, timeCardQuality(locked))

	holdover := fakeOscillatord(t, `{"gnss": {"time_accuracy": 21}, "clock": {"class": "Holdover", "offset": 3}}`)
	require.Equal(t, ptp.ClockQuality{ClockClass: ptp.ClockClass7, ClockAccuracy: ptp.ClockAccuracyUnknown}, timeCardQuality(holdover))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	stopped := ln.Addr().String()
	require.NoError(t, ln.Close())
	require.Equal(t, ptp.ClockQuality{ClockAccuracy: ptp.ClockAccuracyUnknown}, timeCardQuality(stopped))

	stalled, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer stalled.Close()
	start := time.Now()
	require.Equal(t, ptp.ClockQuality{ClockAccuracy: ptp.ClockAccuracyUnknown}, timeCardQuality(stalled.Addr().String()))
	require.Less(t, time.Since(start), time.Second)
}
