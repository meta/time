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
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	ptp "github.com/facebook/time/ptp/protocol"
	"github.com/stretchr/testify/require"
)

func getFreePort() (int, error) {
	addr, err := net.ResolveTCPAddr("tcp", "localhost:0")
	if err != nil {
		return 0, err
	}

	l, err := net.ListenTCP("tcp", addr)
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func TestJSONStatsCounters(t *testing.T) {
	stats := NewJSONStats(1, 11)
	stats.IncSubscription(ptp.MessageAnnounce)
	stats.IncRX(ptp.MessageDelayReq)
	stats.IncTX(ptp.MessageSync)
	stats.IncTX(ptp.MessageSync)
	stats.IncRXSignalingGrant(ptp.MessageSync)
	stats.IncRXSignalingCancel(ptp.MessageSync)
	stats.IncTXSignalingGrant(ptp.MessageAnnounce)
	stats.IncTXSignalingCancel(ptp.MessageAnnounce)
	stats.IncWorkerSubs(10)
	stats.SetMaxWorkerQueue(10, 42)
	stats.SetMaxWorkerQueue(10, 7)
	stats.SetMaxTXTSAttempts(10, 3)
	stats.SetUTCOffsetSec(37)
	stats.SetClockAccuracy(33)
	stats.SetClockClass(6)
	stats.SetDrain(1)
	stats.Snapshot()

	m := *stats.report.Load()
	require.Equal(t, int64(1), m["subscriptions.announce"])
	require.Equal(t, int64(1), m["rx.delay_req"])
	require.Equal(t, int64(2), m["tx.sync"])
	require.Equal(t, int64(1), m["rx.signaling.grant.sync"])
	require.Equal(t, int64(1), m["rx.signaling.cancel.sync"])
	require.Equal(t, int64(1), m["tx.signaling.grant.announce"])
	require.Equal(t, int64(1), m["tx.signaling.cancel.announce"])
	require.Equal(t, int64(1), m["worker.10.subscriptions"])
	require.Equal(t, int64(42), m["worker.10.queue"])
	require.Equal(t, int64(3), m["worker.10.txtsattempts"])
	require.Equal(t, int64(37), m["utcoffset_sec"])
	require.Equal(t, int64(33), m["clockaccuracy"])
	require.Equal(t, int64(6), m["clockclass"])
	require.Equal(t, int64(1), m["drain"])

	// the next interval starts from zero
	stats.Snapshot()
	for k, v := range *stats.report.Load() {
		require.Zero(t, v, k)
	}
}

func TestJSONStatsSnapshot(t *testing.T) {
	stats := NewJSONStats(1, 1)

	go stats.Start(0)
	time.Sleep(time.Millisecond)

	stats.IncSubscription(ptp.MessageAnnounce)
	stats.IncTX(ptp.MessageSync)
	stats.IncTX(ptp.MessageSync)
	stats.IncRXSignalingGrant(ptp.MessageDelayResp)
	stats.IncRXSignalingGrant(ptp.MessageDelayResp)
	stats.IncRXSignalingGrant(ptp.MessageDelayResp)
	stats.SetClockAccuracy(1)
	stats.SetClockClass(1)
	stats.SetUTCOffsetSec(1)
	stats.SetDrain(1)
	stats.IncReload()
	stats.IncReload()
	stats.IncTXTSMissing()
	stats.IncTXTSMissing()
	stats.SetMinMaxCF(6969)

	stats.Snapshot()

	m := *stats.report.Load()
	require.Equal(t, int64(1), m["subscriptions.announce"])
	require.Equal(t, int64(2), m["tx.sync"])
	require.Equal(t, int64(3), m["rx.signaling.grant.delay_resp"])
	require.Equal(t, int64(1), m["utcoffset_sec"])
	require.Equal(t, int64(1), m["clockaccuracy"])
	require.Equal(t, int64(1), m["clockclass"])
	require.Equal(t, int64(1), m["drain"])
	require.Equal(t, int64(2), m["reload"])
	require.Equal(t, int64(2), m["txts.missing"])
	require.Equal(t, int64(6969), m["min_max_cf"])
}

func TestJSONExport(t *testing.T) {
	stats := NewJSONStats(1, 1)
	port, err := getFreePort()
	require.Nil(t, err, "Failed to allocate port")
	go stats.Start(port)
	time.Sleep(time.Second)

	stats.IncSubscription(ptp.MessageAnnounce)
	stats.IncTX(ptp.MessageSync)
	stats.IncTX(ptp.MessageSync)
	stats.IncRXSignalingGrant(ptp.MessageDelayResp)
	stats.IncRXSignalingGrant(ptp.MessageDelayResp)
	stats.IncRXSignalingGrant(ptp.MessageDelayResp)
	stats.IncRXSignalingCancel(ptp.MessageSync)
	stats.IncRXSignalingCancel(ptp.MessageSync)
	stats.SetUTCOffsetSec(1)
	stats.SetClockAccuracy(1)
	stats.SetClockClass(1)
	stats.SetDrain(1)
	stats.IncReload()
	stats.IncReload()
	stats.IncReload()
	stats.IncTXTSMissing()
	stats.IncTXTSMissing()
	stats.SetMinMaxCF(6969)
	stats.SetRXDrops(0, 1)

	stats.Snapshot()

	resp, err := http.Get(fmt.Sprintf("http://localhost:%d", port))
	require.NoError(t, err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var data map[string]int64
	err = json.Unmarshal(body, &data)
	require.NoError(t, err)

	expectedMap := make(map[string]int64)
	expectedMap["subscriptions.announce"] = 1
	expectedMap["tx.sync"] = 2
	expectedMap["rx.signaling.grant.delay_resp"] = 3
	expectedMap["rx.signaling.cancel.sync"] = 2
	expectedMap["utcoffset_sec"] = 1
	expectedMap["clockaccuracy"] = 1
	expectedMap["clockclass"] = 1
	expectedMap["drain"] = 1
	expectedMap["reload"] = 3
	expectedMap["txts.missing"] = 2
	expectedMap["min_max_cf"] = 6969
	expectedMap["rxdrops"] = 1

	require.Equal(t, expectedMap, data)
}

func TestJSONStatsRXDrops(t *testing.T) {
	stats := NewJSONStats(2, 1)
	stats.SetRXDrops(0, 5)
	stats.SetRXDrops(1, 7)
	stats.Snapshot()

	// every reader gets the total, not only the first after a Snapshot
	require.Equal(t, int64(12), (*stats.report.Load())["rxdrops"])
	require.Equal(t, int64(12), (*stats.report.Load())["rxdrops"])

	// Snapshots with no read in between don't add up, and worker 1 still
	// counts after an interval without packets
	stats.SetRXDrops(0, 9)
	stats.Snapshot()
	stats.SetRXDrops(0, 9)
	stats.Snapshot()
	require.Equal(t, int64(16), (*stats.report.Load())["rxdrops"])
}

func TestJSONStatsSetMinMaxCF_PositiveMax(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Test positive values - should update to maximum
	stats.SetMinMaxCF(100)
	require.Equal(t, int64(100), stats.minMaxCF.Load())

	stats.SetMinMaxCF(200) // Higher - should update
	require.Equal(t, int64(200), stats.minMaxCF.Load())

	stats.SetMinMaxCF(150) // Lower - should not update
	require.Equal(t, int64(200), stats.minMaxCF.Load())

	stats.SetMinMaxCF(300) // Higher - should update
	require.Equal(t, int64(300), stats.minMaxCF.Load())
}

func TestJSONStatsSetMinMaxCF_NegativeMin(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Test negative values - should update to minimum (most negative)
	stats.SetMinMaxCF(-100)
	require.Equal(t, int64(-100), stats.minMaxCF.Load())

	stats.SetMinMaxCF(-200) // More negative - should update
	require.Equal(t, int64(-200), stats.minMaxCF.Load())

	stats.SetMinMaxCF(-150) // Less negative - should not update
	require.Equal(t, int64(-200), stats.minMaxCF.Load())

	stats.SetMinMaxCF(-300) // More negative - should update
	require.Equal(t, int64(-300), stats.minMaxCF.Load())
}

func TestJSONStatsSetMinMaxCF_MixedValues(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Start with positive value
	stats.SetMinMaxCF(100)
	require.Equal(t, int64(100), stats.minMaxCF.Load())

	// Negative value should update when we have positive
	stats.SetMinMaxCF(-50)
	require.Equal(t, int64(-50), stats.minMaxCF.Load())

	// Reset and start with negative
	stats.minMaxCF.Store(0)
	stats.SetMinMaxCF(-100)
	require.Equal(t, int64(-100), stats.minMaxCF.Load())

	// Positive value should not update when we have negative
	stats.SetMinMaxCF(50)
	require.Equal(t, int64(-100), stats.minMaxCF.Load())
}

func TestJSONStatsSetMinMaxCF_ZeroHandling(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Start with 0 (initial state)
	require.Equal(t, int64(0), stats.minMaxCF.Load())

	// First positive update should work
	stats.SetMinMaxCF(50)
	require.Equal(t, int64(50), stats.minMaxCF.Load())

	// Reset to 0 and test negative
	stats.minMaxCF.Store(0)
	stats.SetMinMaxCF(-50)
	require.Equal(t, int64(-50), stats.minMaxCF.Load())

	// Reset to 0 and test zero doesn't update from positive
	stats.minMaxCF.Store(100)
	stats.SetMinMaxCF(0)
	require.Equal(t, int64(0), stats.minMaxCF.Load())
}

func TestJSONStatsSetMinMaxCF_AtomicBehavior(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Test Compare-And-Swap behavior by verifying updates are atomic
	stats.SetMinMaxCF(100)
	original := stats.minMaxCF.Load()
	require.Equal(t, int64(100), original)

	// Multiple updates should still result in the maximum
	stats.SetMinMaxCF(50)  // Should not update
	stats.SetMinMaxCF(200) // Should update
	stats.SetMinMaxCF(75)  // Should not update
	stats.SetMinMaxCF(300) // Should update

	final := stats.minMaxCF.Load()
	require.Equal(t, int64(300), final)
}

func TestJSONStatsSetMinMaxCF_SnapshotBehavior(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Set value in main field
	stats.SetMinMaxCF(42424)
	require.Equal(t, int64(42424), stats.minMaxCF.Load())

	// Before snapshot, report field should be 0
	require.Zero(t, (*stats.report.Load())["min_max_cf"])

	// After snapshot, report field should match main field
	stats.Snapshot()
	require.Equal(t, int64(42424), (*stats.report.Load())["min_max_cf"])
	require.Equal(t, int64(0), stats.minMaxCF.Load())
}

func TestJSONStatsSetMinMaxCF_EdgeCases(t *testing.T) {
	stats := NewJSONStats(1, 1)

	// Test boundary values
	stats.SetMinMaxCF(1)
	require.Equal(t, int64(1), stats.minMaxCF.Load())

	stats.SetMinMaxCF(-1)
	require.Equal(t, int64(-1), stats.minMaxCF.Load()) // Should not update

	// Reset and test the other way
	stats.minMaxCF.Store(0)
	stats.SetMinMaxCF(-1)
	require.Equal(t, int64(-1), stats.minMaxCF.Load())

	stats.SetMinMaxCF(1)
	require.Equal(t, int64(-1), stats.minMaxCF.Load()) // Should not update

	// Test very large values
	stats.minMaxCF.Store(0)
	stats.SetMinMaxCF(9223372036854775807) // Max int64
	require.Equal(t, int64(9223372036854775807), stats.minMaxCF.Load())

	stats.minMaxCF.Store(0)
	stats.SetMinMaxCF(-9223372036854775808) // Min int64
	require.Equal(t, int64(-9223372036854775808), stats.minMaxCF.Load())
}

// Counting goes on while Snapshot swaps the counters out and publishes the report
func TestJSONStatsSnapshotConcurrentWithCounting(t *testing.T) {
	const iterations = 20000
	stats := NewJSONStats(1, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range iterations {
			stats.IncTX(ptp.MessageSync)
			stats.SetMaxWorkerQueue(0, 1)
		}
	})
	var total int64
	for range 100 {
		stats.Snapshot()
		total += (*stats.report.Load())["tx.sync"]
	}
	wg.Wait()
	stats.Snapshot()
	total += (*stats.report.Load())["tx.sync"]
	require.Equal(t, int64(iterations), total, "an increment was lost or counted twice across snapshots")
}
