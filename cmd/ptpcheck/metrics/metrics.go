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
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	ptp "github.com/facebook/time/ptp/protocol"
	"github.com/facebook/time/ptp/sptp/stats"
	"github.com/facebook/time/servo"
	log "github.com/sirupsen/logrus"
)

// Handler is a handler for a metrics endpoint
type Handler struct {
	maxOffset   float64
	lastOffset  float64
	lastUpdate  int64
	offsets     *list.List
	offsetsLock sync.Mutex
	gm          atomic.Pointer[stats.Stat]
}

// maxSamples is the maximum samples considered for calculating min/max offset
const maxSamples = 60

// RunMetricsServer starts a metrics server on the given port
func RunMetricsServer(monitoringPort uint, handler *Handler) error {
	log.Infof("Starting HTTP JSON metrics server - query at localhost:%d/metrics", monitoringPort)
	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", monitoringPort),
		ReadTimeout:  time.Second,
		WriteTimeout: time.Second,
	}
	http.Handle("/metrics", handler)
	http.HandleFunc("/", handler.serveGMStats) // sptp's stats path, read by fbclock -sptp
	return server.ListenAndServe()
}

// ObserveOffset sets the value of the ts2phc offset metrics
func (h *Handler) ObserveOffset(offset float64) {
	h.offsetsLock.Lock()
	if h.offsets == nil {
		h.offsets = list.New()
	}
	if h.offsets.Len() >= maxSamples {
		for h.offsets.Len() >= maxSamples {
			h.offsets.Remove(h.offsets.Back())
		}
	}
	h.offsets.PushFront(offset)
	// maxOffset is the signed value of the largest-magnitude sample in the
	// window, so a window peaking at -100 reports -100 rather than +100.
	var maxOffset float64
	for elem := h.offsets.Front(); elem != nil; elem = elem.Next() {
		v := elem.Value.(float64)
		if math.Abs(v) > math.Abs(maxOffset) {
			maxOffset = v
		}
	}
	h.maxOffset = maxOffset
	h.lastOffset = offset
	h.lastUpdate = time.Now().Unix()
	h.offsetsLock.Unlock()
}

// ObserveSync reports a sync on / as sptp reports its selected grandmaster, rated no better than the source's quality
func (h *Handler) ObserveSync(
	source string, quality ptp.ClockQuality, ingress time.Time, offset time.Duration, state servo.State,
) {
	h.offsetsLock.Lock()
	tracking := ptp.ClockAccuracyFromOffset(time.Duration(h.maxOffset))
	h.offsetsLock.Unlock()
	quality.ClockAccuracy = max(quality.ClockAccuracy, tracking) // a higher ClockAccuracy is worse
	h.gm.Store(&stats.Stat{
		GMAddress:    source,
		ClockQuality: quality,
		GMPresent:    1,
		IngressTime:  ingress.UnixNano(),
		Offset:       float64(offset),
		Selected:     true,
		ServoState:   int(state),
	})
}

// ObserveSyncError reports a failed sync on / as sptp reports a grandmaster that did not answer
func (h *Handler) ObserveSyncError(source string, err error) {
	h.gm.Store(&stats.Stat{GMAddress: source, Error: err.Error()})
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, h.getMetrics())
}

func (h *Handler) serveGMStats(w http.ResponseWriter, _ *http.Request) {
	gms := stats.Stats{}
	if gm := h.gm.Load(); gm != nil {
		gms = append(gms, gm)
	}
	writeJSON(w, gms)
}

func writeJSON(w http.ResponseWriter, v any) {
	js, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err = w.Write(js); err != nil {
		log.Errorf("Failed to reply to metrics request %v", err)
	}
}

func (h *Handler) getMetrics() map[string]float64 {
	h.offsetsLock.Lock()
	defer h.offsetsLock.Unlock()
	return map[string]float64{
		"offset.ns": h.lastOffset,
		// .60 reflects the maxSamples window the peak is computed over.
		"offset.max.60": h.maxOffset,
		"last_update":   float64(h.lastUpdate),
	}
}
