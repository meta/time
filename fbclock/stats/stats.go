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
	"maps"
	"sync"
)

var mux sync.Mutex

// Server is a stats server interface
type Server interface {
	// Reset atomically sets all the counters to 0
	Reset()
	SetCounter(key string, val int64)
	// SetCounters sets the counters at once: a reader gets all of them or none
	SetCounters(counters map[string]int64)
	UpdateCounterBy(key string, count int64)
}

// Stats is an implementation of
type Stats struct {
	// guarded by mux; read it through Get, never directly
	counters map[string]int64
}

// NewStats created new instance of Stats
func NewStats() *Stats {
	return &Stats{
		counters: map[string]int64{},
	}
}

// UpdateCounterBy will increment counter
func (s Stats) UpdateCounterBy(key string, count int64) {
	mux.Lock()
	s.counters[key] += count
	mux.Unlock()
}

// SetCounter will set a counter to the provided value.
func (s Stats) SetCounter(key string, val int64) {
	mux.Lock()
	s.counters[key] = val
	mux.Unlock()
}

// SetCounters sets the counters at once: a reader gets all of them or none
func (s Stats) SetCounters(counters map[string]int64) {
	mux.Lock()
	maps.Copy(s.counters, counters)
	mux.Unlock()
}

// Get returns an map of counters
func (s Stats) Get() map[string]int64 {
	ret := make(map[string]int64)
	mux.Lock()
	maps.Copy(ret, s.counters)
	mux.Unlock()
	return ret
}

// Copy all key-values between maps
func (s Stats) Copy(dst *Stats) {
	mux.Lock()
	maps.Copy(dst.counters, s.counters)
	mux.Unlock()
}

// Reset all the values of counters
func (s Stats) Reset() {
	mux.Lock()
	for k := range s.counters {
		s.counters[k] = 0
	}
	mux.Unlock()
}
