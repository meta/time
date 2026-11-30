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
	"strings"
	"sync/atomic"
	"testing"

	ptp "github.com/facebook/time/ptp/protocol"
	"github.com/stretchr/testify/require"
)

// delayReqStats is the stats work of one DELAY_REQ
func delayReqStats(st *JSONStats, worker int) {
	st.SetRXDrops(worker, 0)
	st.IncRX(ptp.MessageDelayReq)
	st.IncTX(ptp.MessageSync)
	st.SetMaxTXTSAttempts(worker, 1)
	st.IncTX(ptp.MessageAnnounce)
	st.SetMaxWorkerQueue(worker, 5)
}

func BenchmarkJSONStatsDelayReq(b *testing.B) {
	const workers = 64
	st := NewJSONStats(workers, workers)
	var ids atomic.Int64
	b.RunParallel(func(pb *testing.PB) {
		worker := int(ids.Add(1)) % workers
		for pb.Next() {
			delayReqStats(st, worker)
		}
	})
}

func TestJSONStatsDelayReqZeroAlloc(t *testing.T) {
	st := NewJSONStats(1, 1)
	require.Zero(t, testing.AllocsPerRun(100, func() { delayReqStats(st, 0) }))
}

// The metric names are the ones master built with fmt.Sprintf over the message types it saw
func TestCountersSnapshotNames(t *testing.T) {
	var c Counters
	c.SendWorkers = make([]SendWorkerCounters, 3)
	c.RXDrops = make([]atomic.Int64, 1)
	families := []*PerType{&c.Subscriptions, &c.RX, &c.TX, &c.RXSignalingGrant, &c.RXSignalingCancel, &c.TXSignalingGrant, &c.TXSignalingCancel}
	prefixes := []string{"subscriptions", "rx", "tx", "rx.signaling.grant", "rx.signaling.cancel", "tx.signaling.grant", "tx.signaling.cancel"}
	want := map[string]int64{}
	for i, f := range families {
		for mt := range len(f) {
			f[mt].Add(1)
			want[fmt.Sprintf("%s.%s", prefixes[i], strings.ToLower(ptp.MessageType(mt).String()))]++
		}
	}
	for id := range c.SendWorkers {
		c.SendWorkers[id].Queue.Store(1)
		c.SendWorkers[id].Subscriptions.Store(1)
		c.SendWorkers[id].TXTSAttempts.Store(1)
		want[fmt.Sprintf("worker.%d.queue", id)] = 1
		want[fmt.Sprintf("worker.%d.subscriptions", id)] = 1
		want[fmt.Sprintf("worker.%d.txtsattempts", id)] = 1
	}
	for _, k := range []string{"rxdrops", "utcoffset_sec", "clockaccuracy", "clockclass", "drain", "reload", "txts.missing", "min_max_cf"} {
		want[k] = 0
	}
	require.Equal(t, want, c.snapshot(nil))
	// unnamed types share "rx." and so on, as on master; only 4-7 and 14-15 can arrive in a 4-bit field
	require.Equal(t, int64(256-len(ptp.MessageTypeToString)), want["rx."])
}

func TestCountersSnapshot(t *testing.T) {
	var c Counters
	c.SendWorkers = make([]SendWorkerCounters, 2)
	c.RXDrops = make([]atomic.Int64, 2)
	c.Subscriptions[ptp.MessageAnnounce].Store(1)
	c.TX[ptp.MessageSync].Store(2)
	c.RXSignalingGrant[ptp.MessageDelayResp].Store(3)
	c.RXSignalingCancel[ptp.MessageSync].Store(1)
	c.SendWorkers[1].Queue.Store(4)
	c.UTCOffsetSec.Store(1)
	c.ClockAccuracy.Store(42)
	c.ClockClass.Store(6)
	c.Drain.Store(1)
	c.Reload.Store(2)
	c.TXTSMissing.Store(5)
	c.MinMaxCF.Store(6969)
	c.RXDrops[0].Store(60)
	c.RXDrops[1].Store(9)

	m := c.snapshot(nil)
	require.Equal(t, map[string]int64{
		"subscriptions.announce":        1,
		"tx.sync":                       2,
		"rx.signaling.grant.delay_resp": 3,
		"rx.signaling.cancel.sync":      1,
		"worker.1.queue":                4,
		"utcoffset_sec":                 1,
		"clockaccuracy":                 42,
		"clockclass":                    6,
		"drain":                         1,
		"reload":                        2,
		"txts.missing":                  5,
		"min_max_cf":                    6969,
		"rxdrops":                       69,
	}, m)

	// a metric seen once stays reported; socket drops are cumulative in the kernel, the rest restarts
	m = c.snapshot(m)
	require.Equal(t, map[string]int64{
		"subscriptions.announce":        0,
		"tx.sync":                       0,
		"rx.signaling.grant.delay_resp": 0,
		"rx.signaling.cancel.sync":      0,
		"worker.1.queue":                0,
		"utcoffset_sec":                 0,
		"clockaccuracy":                 0,
		"clockclass":                    0,
		"drain":                         0,
		"reload":                        0,
		"txts.missing":                  0,
		"min_max_cf":                    0,
		"rxdrops":                       69,
	}, m)
}
