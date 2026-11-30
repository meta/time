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

/*
Package stats implements statistics collection and reporting.
It is used by server to report internal statistics, such as number of
requests and responses.
*/
package stats

import (
	"fmt"
	"strings"
	"sync/atomic"

	ptp "github.com/facebook/time/ptp/protocol"
)

// Stats is a metric collection interface
type Stats interface {
	// Start starts a stat reporter
	// Use this for passive reporters
	Start(monitoringport int)

	// Snapshot the values so they can be reported atomically
	Snapshot()

	// IncSubscription atomically add 1 to the counter
	IncSubscription(t ptp.MessageType)

	// IncRX atomically add 1 to the counter
	IncRX(t ptp.MessageType)

	// IncTX atomically add 1 to the counter
	IncTX(t ptp.MessageType)

	// IncRXSignalingGrant atomically add 1 to the counter
	IncRXSignalingGrant(t ptp.MessageType)

	// IncRXSignalingCancel atomically add 1 to the counter
	IncRXSignalingCancel(t ptp.MessageType)

	// IncTXSignalingGrant atomically add 1 to the counter
	IncTXSignalingGrant(t ptp.MessageType)

	// IncTXSignalingCancel atomically add 1 to the counter
	IncTXSignalingCancel(t ptp.MessageType)

	// IncWorkerSubs atomically add 1 to the counter
	IncWorkerSubs(workerid int)

	// IncReload atomically add 1 to the counter
	IncReload()

	// SetMaxWorkerQueue atomically sets worker queue len
	SetMaxWorkerQueue(workerid int, queue int64)

	// SetMaxTXTSAttempts atomically sets number of retries for get latest TX timestamp
	SetMaxTXTSAttempts(workerid int, retries int64)

	// IncTXTSMissing atomically increments the counter when all retries to get latest TX timestamp exceeded
	IncTXTSMissing()

	// SetMinMaxCF atomically sets min/max CF value observed
	SetMinMaxCF(cf int64)

	// SetUTCOffsetSec atomically sets the utcoffset
	SetUTCOffsetSec(utcoffsetSec int64)

	// SetClockAccuracy atomically sets the clock accuracy
	SetClockAccuracy(clockaccuracy int64)

	// SetClockClass atomically sets the clock class
	SetClockClass(clockclass int64)

	// SetDrain atomically sets the drain status
	SetDrain(drain int64)

	// SetRXDrops sets per-worker socket drops
	SetRXDrops(rworker int, drops int64)
}

// perType holds a counter for every possible PTP message type
type perType [256]atomic.Int64

// sendWorkerCounters are updated only by their send worker
type sendWorkerCounters struct {
	queue         atomic.Int64
	subscriptions atomic.Int64
	txtsAttempts  atomic.Int64
}

// counters hold what was measured since the last snapshot, except rxDrops,
// which are the kernel's cumulative socket drops per receive worker
type counters struct {
	rx                perType
	tx                perType
	subscriptions     perType
	rxSignalingGrant  perType
	rxSignalingCancel perType
	txSignalingGrant  perType
	txSignalingCancel perType
	sendWorkers       []sendWorkerCounters
	rxDrops           []atomic.Int64
	utcOffsetSec      atomic.Int64
	clockAccuracy     atomic.Int64
	clockClass        atomic.Int64
	drain             atomic.Int64
	reload            atomic.Int64
	txtsMissing       atomic.Int64
	minMaxCF          atomic.Int64
}

// storeMax raises c to v; no CAS, so only one goroutine may raise a given c
func storeMax(c *atomic.Int64, v int64) {
	if v > c.Load() {
		c.Store(v)
	}
}

// snapshot returns the metrics by name and restarts the counters, except rxdrops.
// A metric stays reported once it has counted, at 0 while idle, as listed in prev.
func (c *counters) snapshot(prev map[string]int64) map[string]int64 {
	m := make(map[string]int64, len(prev))
	for name := range prev {
		m[name] = 0
	}
	// reserved message types have no name and share one key, so their counts add up
	add := func(name string, v int64) {
		if v != 0 {
			m[name] += v
		}
	}
	for t := range len(c.rx) {
		mt := strings.ToLower(ptp.MessageType(t).String())
		add(fmt.Sprintf("subscriptions.%s", mt), c.subscriptions[t].Swap(0))
		add(fmt.Sprintf("rx.%s", mt), c.rx[t].Swap(0))
		add(fmt.Sprintf("tx.%s", mt), c.tx[t].Swap(0))
		add(fmt.Sprintf("rx.signaling.grant.%s", mt), c.rxSignalingGrant[t].Swap(0))
		add(fmt.Sprintf("rx.signaling.cancel.%s", mt), c.rxSignalingCancel[t].Swap(0))
		add(fmt.Sprintf("tx.signaling.grant.%s", mt), c.txSignalingGrant[t].Swap(0))
		add(fmt.Sprintf("tx.signaling.cancel.%s", mt), c.txSignalingCancel[t].Swap(0))
	}
	for id := range c.sendWorkers {
		w := &c.sendWorkers[id]
		add(fmt.Sprintf("worker.%d.queue", id), w.queue.Swap(0))
		add(fmt.Sprintf("worker.%d.subscriptions", id), w.subscriptions.Swap(0))
		add(fmt.Sprintf("worker.%d.txtsattempts", id), w.txtsAttempts.Swap(0))
	}
	var drops int64
	for i := range c.rxDrops {
		drops += c.rxDrops[i].Load()
	}
	m["rxdrops"] = drops
	m["utcoffset_sec"] = c.utcOffsetSec.Swap(0)
	m["clockaccuracy"] = c.clockAccuracy.Swap(0)
	m["clockclass"] = c.clockClass.Swap(0)
	m["drain"] = c.drain.Swap(0)
	m["reload"] = c.reload.Swap(0)
	m["txts.missing"] = c.txtsMissing.Swap(0)
	m["min_max_cf"] = c.minMaxCF.Swap(0)
	return m
}
