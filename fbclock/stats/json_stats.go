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
	"net"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	log "github.com/sirupsen/logrus"
)

// JSONStats is what we want to report as stats via http
type JSONStats struct {
	Stats
}

// NewJSONStats returns a new JSONStats
func NewJSONStats() *JSONStats {
	return &JSONStats{Stats: *NewStats()}
}

// Start runs http server, exiting if it cannot bind the port
func (s *JSONStats) Start(monitoringport int) {
	s.serve(mustListen(monitoringport))
}

// mustListen binds the monitoring port, exiting if it cannot
func mustListen(monitoringport int) net.Listener {
	l, err := listen(monitoringport)
	if err != nil {
		log.Fatalf("Failed to start listener: %v", err)
	}
	return l
}

func listen(monitoringport int) (net.Listener, error) {
	addr := fmt.Sprintf(":%d", monitoringport)
	log.Infof("Starting http stats server on %s", addr)
	return net.Listen("tcp", addr)
}

func (s *JSONStats) serve(l net.Listener) {
	runServer(l, s.handler())
}

// runServer serves h on l, exiting if it cannot
func runServer(l net.Listener, h http.Handler) {
	server := &http.Server{
		Handler:      h,
		ReadTimeout:  time.Second,
		WriteTimeout: time.Second,
	}
	if err := server.Serve(l); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}

func (s *JSONStats) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/stats", s.handleStatsRequest)
	mux.HandleFunc("/counters", s.handleCountersRequest)
	return mux
}

// GetCounters returns all counters with process stats, named as fb303 exports them
func (s *JSONStats) GetCounters() map[string]int64 {
	return counters(s.Stats)
}

// counters is every counter of s under clock., with the process stats, named as fb303 exports them
func counters(s Stats) map[string]int64 {
	res := map[string]int64{
		"go.runtime.num_goroutines": int64(runtime.NumGoroutine()),
	}
	if proc, err := process.NewProcess(int32(os.Getpid())); err == nil { //nolint:gosec
		if mem, err := proc.MemoryInfo(); err == nil {
			res["go.process.rss"] = int64(mem.RSS) //nolint:gosec
		}
	}
	for k, v := range s.Get() {
		res[fmt.Sprintf("clock.%s", k)] = v
	}
	return res
}

// handleStatsRequest serves every counter under its bare name
func (s *JSONStats) handleStatsRequest(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.Get())
}

// handleCountersRequest serves the counters to collect
func (s *JSONStats) handleCountersRequest(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.GetCounters())
}

func writeJSON(w http.ResponseWriter, counters map[string]int64) {
	js, err := json.Marshal(counters)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err = w.Write(js); err != nil {
		log.Errorf("Failed to reply: %v", err)
	}
}
