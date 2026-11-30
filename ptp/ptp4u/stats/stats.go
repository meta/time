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

// PerType holds a counter for every possible PTP message type
type PerType [256]atomic.Int64

// SendWorkerCounters are updated only by their send worker
type SendWorkerCounters struct {
	Queue         atomic.Int64
	Subscriptions atomic.Int64
	TXTSAttempts  atomic.Int64
}

// Counters implement the counting methods of Stats with atomics only.
// A Stats implementation embeds them and reports their values in Snapshot.
type Counters struct {
	RX                PerType
	TX                PerType
	Subscriptions     PerType
	RXSignalingGrant  PerType
	RXSignalingCancel PerType
	TXSignalingGrant  PerType
	TXSignalingCancel PerType
	SendWorkers       []SendWorkerCounters
	// RXDrops are the kernel's cumulative socket drops per receive worker
	RXDrops       []atomic.Int64
	UTCOffsetSec  atomic.Int64
	ClockAccuracy atomic.Int64
	ClockClass    atomic.Int64
	Drain         atomic.Int64
	Reload        atomic.Int64
	TXTSMissing   atomic.Int64
	MinMaxCF      atomic.Int64
}

// storeMax raises c to v; no CAS, so only one goroutine may raise a given c
func storeMax(c *atomic.Int64, v int64) {
	if v > c.Load() {
		c.Store(v)
	}
}

// snapshot returns the metrics by name and restarts the counters, except rxdrops.
// A metric stays reported once it has counted, at 0 while idle, as listed in prev.
func (c *Counters) snapshot(prev map[string]int64) map[string]int64 {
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
	for t := range len(c.RX) {
		mt := strings.ToLower(ptp.MessageType(t).String())
		add(fmt.Sprintf("subscriptions.%s", mt), c.Subscriptions[t].Swap(0))
		add(fmt.Sprintf("rx.%s", mt), c.RX[t].Swap(0))
		add(fmt.Sprintf("tx.%s", mt), c.TX[t].Swap(0))
		add(fmt.Sprintf("rx.signaling.grant.%s", mt), c.RXSignalingGrant[t].Swap(0))
		add(fmt.Sprintf("rx.signaling.cancel.%s", mt), c.RXSignalingCancel[t].Swap(0))
		add(fmt.Sprintf("tx.signaling.grant.%s", mt), c.TXSignalingGrant[t].Swap(0))
		add(fmt.Sprintf("tx.signaling.cancel.%s", mt), c.TXSignalingCancel[t].Swap(0))
	}
	for id := range c.SendWorkers {
		w := &c.SendWorkers[id]
		add(fmt.Sprintf("worker.%d.queue", id), w.Queue.Swap(0))
		add(fmt.Sprintf("worker.%d.subscriptions", id), w.Subscriptions.Swap(0))
		add(fmt.Sprintf("worker.%d.txtsattempts", id), w.TXTSAttempts.Swap(0))
	}
	var drops int64
	for i := range c.RXDrops {
		drops += c.RXDrops[i].Load()
	}
	m["rxdrops"] = drops
	m["utcoffset_sec"] = c.UTCOffsetSec.Swap(0)
	m["clockaccuracy"] = c.ClockAccuracy.Swap(0)
	m["clockclass"] = c.ClockClass.Swap(0)
	m["drain"] = c.Drain.Swap(0)
	m["reload"] = c.Reload.Swap(0)
	m["txts.missing"] = c.TXTSMissing.Swap(0)
	m["min_max_cf"] = c.MinMaxCF.Swap(0)
	return m
}

// IncSubscription atomically add 1 to the counter
func (c *Counters) IncSubscription(t ptp.MessageType) { c.Subscriptions[t].Add(1) }

// IncRX atomically add 1 to the counter
func (c *Counters) IncRX(t ptp.MessageType) { c.RX[t].Add(1) }

// IncTX atomically add 1 to the counter
func (c *Counters) IncTX(t ptp.MessageType) { c.TX[t].Add(1) }

// IncRXSignalingGrant atomically add 1 to the counter
func (c *Counters) IncRXSignalingGrant(t ptp.MessageType) { c.RXSignalingGrant[t].Add(1) }

// IncRXSignalingCancel atomically add 1 to the counter
func (c *Counters) IncRXSignalingCancel(t ptp.MessageType) { c.RXSignalingCancel[t].Add(1) }

// IncTXSignalingGrant atomically add 1 to the counter
func (c *Counters) IncTXSignalingGrant(t ptp.MessageType) { c.TXSignalingGrant[t].Add(1) }

// IncTXSignalingCancel atomically add 1 to the counter
func (c *Counters) IncTXSignalingCancel(t ptp.MessageType) { c.TXSignalingCancel[t].Add(1) }

// IncWorkerSubs atomically add 1 to the counter
func (c *Counters) IncWorkerSubs(workerid int) { c.SendWorkers[workerid].Subscriptions.Add(1) }

// IncReload atomically add 1 to the counter
func (c *Counters) IncReload() { c.Reload.Add(1) }

// SetMaxWorkerQueue atomically sets worker queue len
func (c *Counters) SetMaxWorkerQueue(workerid int, queue int64) {
	storeMax(&c.SendWorkers[workerid].Queue, queue)
}

// SetMaxTXTSAttempts atomically sets number of retries for get latest TX timestamp
func (c *Counters) SetMaxTXTSAttempts(workerid int, attempts int64) {
	storeMax(&c.SendWorkers[workerid].TXTSAttempts, attempts)
}

// IncTXTSMissing atomically increments the counter when all retries to get latest TX timestamp exceeded
func (c *Counters) IncTXTSMissing() { c.TXTSMissing.Add(1) }

// SetMinMaxCF atomically sets max CF value observed (assuming all CF values are positive)
// or min CF (if any CF values are negative)
// CF values may be negative if PTP TCs are malfunctioning
func (c *Counters) SetMinMaxCF(cf int64) {
	for {
		mmCF := c.MinMaxCF.Load()
		var shouldUpdate bool

		if cf > 0 && mmCF >= 0 && cf > mmCF {
			shouldUpdate = true
		} else if cf <= 0 && cf < mmCF {
			shouldUpdate = true
		}

		if !shouldUpdate {
			return
		}

		// Atomically compare and swap - retry if another goroutine modified the value
		if c.MinMaxCF.CompareAndSwap(mmCF, cf) {
			return
		}
		// If CompareAndSwap failed, another goroutine modified the value
		// Continue the loop to retry with the new value
	}
}

// SetUTCOffsetSec atomically sets the utcoffset
func (c *Counters) SetUTCOffsetSec(utcoffsetSec int64) { c.UTCOffsetSec.Store(utcoffsetSec) }

// SetClockAccuracy atomically sets the clock accuracy
func (c *Counters) SetClockAccuracy(clockaccuracy int64) { c.ClockAccuracy.Store(clockaccuracy) }

// SetClockClass atomically sets the clock class
func (c *Counters) SetClockClass(clockclass int64) { c.ClockClass.Store(clockclass) }

// SetDrain atomically sets the drain status
func (c *Counters) SetDrain(drain int64) { c.Drain.Store(drain) }

// SetRXDrops sets the socket drops the kernel reported for the receive worker
func (c *Counters) SetRXDrops(rworker int, drops int64) {
	// drops rarely change, and not writing keeps the slot's cache line shared
	if c.RXDrops[rworker].Load() != drops {
		c.RXDrops[rworker].Store(drops)
	}
}
