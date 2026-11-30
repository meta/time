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
	"net/http"
	"sync/atomic"

	ptp "github.com/facebook/time/ptp/protocol"
	log "github.com/sirupsen/logrus"
)

// JSONStats is what we want to report as stats via http
type JSONStats struct {
	counters
	// report is the last snapshot, served until the next one replaces it
	report atomic.Pointer[map[string]int64]
}

// NewJSONStats returns a new JSONStats for the given number of receive and send workers
func NewJSONStats(recvWorkers, sendWorkers int) *JSONStats {
	s := &JSONStats{}
	s.rxDrops = make([]atomic.Int64, recvWorkers)
	s.sendWorkers = make([]sendWorkerCounters, sendWorkers)
	m := s.snapshot(nil)
	s.report.Store(&m)
	return s
}

// Start runs http server and initializes maps
func (s *JSONStats) Start(monitoringport int) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRequest)
	addr := fmt.Sprintf(":%d", monitoringport)
	log.Infof("Starting http json server on %s", addr)
	err := http.ListenAndServe(addr, mux)
	if err != nil {
		log.Fatalf("Failed to start listener: %v", err)
	}
}

// Snapshot the values so they can be reported atomically
func (s *JSONStats) Snapshot() {
	m := s.snapshot(*s.report.Load())
	s.report.Store(&m)
}

// handleRequest is a handler used for all http monitoring requests
func (s *JSONStats) handleRequest(w http.ResponseWriter, _ *http.Request) {
	js, err := json.Marshal(*s.report.Load())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err = w.Write(js); err != nil {
		log.Errorf("Failed to reply: %v", err)
	}
}

// IncSubscription atomically add 1 to the counter
func (s *JSONStats) IncSubscription(t ptp.MessageType) { s.subscriptions[t].Add(1) }

// IncRX atomically add 1 to the counter
func (s *JSONStats) IncRX(t ptp.MessageType) { s.rx[t].Add(1) }

// IncTX atomically add 1 to the counter
func (s *JSONStats) IncTX(t ptp.MessageType) { s.tx[t].Add(1) }

// IncRXSignalingGrant atomically add 1 to the counter
func (s *JSONStats) IncRXSignalingGrant(t ptp.MessageType) { s.rxSignalingGrant[t].Add(1) }

// IncRXSignalingCancel atomically add 1 to the counter
func (s *JSONStats) IncRXSignalingCancel(t ptp.MessageType) { s.rxSignalingCancel[t].Add(1) }

// IncTXSignalingGrant atomically add 1 to the counter
func (s *JSONStats) IncTXSignalingGrant(t ptp.MessageType) { s.txSignalingGrant[t].Add(1) }

// IncTXSignalingCancel atomically add 1 to the counter
func (s *JSONStats) IncTXSignalingCancel(t ptp.MessageType) { s.txSignalingCancel[t].Add(1) }

// IncWorkerSubs atomically add 1 to the counter
func (s *JSONStats) IncWorkerSubs(workerid int) { s.sendWorkers[workerid].subscriptions.Add(1) }

// IncReload atomically add 1 to the counter
func (s *JSONStats) IncReload() { s.reload.Add(1) }

// SetMaxWorkerQueue atomically sets worker queue len
func (s *JSONStats) SetMaxWorkerQueue(workerid int, queue int64) {
	storeMax(&s.sendWorkers[workerid].queue, queue)
}

// SetMaxTXTSAttempts atomically sets number of retries for get latest TX timestamp
func (s *JSONStats) SetMaxTXTSAttempts(workerid int, attempts int64) {
	storeMax(&s.sendWorkers[workerid].txtsAttempts, attempts)
}

// IncTXTSMissing atomically increments the counter when all retries to get latest TX timestamp exceeded
func (s *JSONStats) IncTXTSMissing() { s.txtsMissing.Add(1) }

// SetMinMaxCF atomically sets max CF value observed (assuming all CF values are positive)
// or min CF (if any CF values are negative)
// CF values may be negative if PTP TCs are malfunctioning
func (s *JSONStats) SetMinMaxCF(cf int64) {
	for {
		mmCF := s.minMaxCF.Load()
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
		if s.minMaxCF.CompareAndSwap(mmCF, cf) {
			return
		}
		// If CompareAndSwap failed, another goroutine modified the value
		// Continue the loop to retry with the new value
	}
}

// SetUTCOffsetSec atomically sets the utcoffset
func (s *JSONStats) SetUTCOffsetSec(utcoffsetSec int64) { s.utcOffsetSec.Store(utcoffsetSec) }

// SetClockAccuracy atomically sets the clock accuracy
func (s *JSONStats) SetClockAccuracy(clockaccuracy int64) { s.clockAccuracy.Store(clockaccuracy) }

// SetClockClass atomically sets the clock class
func (s *JSONStats) SetClockClass(clockclass int64) { s.clockClass.Store(clockclass) }

// SetDrain atomically sets the drain status
func (s *JSONStats) SetDrain(drain int64) { s.drain.Store(drain) }

// SetRXDrops sets the socket drops the kernel reported for the receive worker
func (s *JSONStats) SetRXDrops(rworker int, drops int64) {
	// drops rarely change, and not writing keeps the slot's cache line shared
	if s.rxDrops[rworker].Load() != drops {
		s.rxDrops[rworker].Store(drops)
	}
}
