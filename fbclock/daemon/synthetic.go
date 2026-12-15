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

package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/facebook/time/fbclock"
	"github.com/facebook/time/fbclock/stats"
	log "github.com/sirupsen/logrus"
)

// timeReader is the part of fbclock a window reads
type timeReader interface {
	GetTime() (*fbclock.TrueTime, error)
}

// synthetic reads the ntp section of fbclock data v3 window after window, as `ptpcheck fbclock --v3 --sources ntp`
// does for the fbagent collectors, and reports each window in the daemon's stats
type synthetic struct {
	requests int64
	window   time.Duration
	stats    stats.Server
}

// newSynthetic reads at the fbagent collectors' rate: 10000 reads a minute
func (s *Daemon) newSynthetic() *synthetic {
	return &synthetic{requests: 10000, window: time.Minute, stats: s.stats}
}

func (s *synthetic) run(ctx context.Context) {
	for ctx.Err() == nil {
		clock, err := fbclock.NewFBClockV3(fbclock.Options{Sources: fbclock.SourceNTP})
		s.readWindow(ctx, clock, err)
		if err != nil {
			continue
		}
		if err := clock.Close(); err != nil {
			log.Warningf("fbclock synthetic: %v", err)
		}
	}
}

// readWindow reads r for one window, or waits the window out counting the failed open, and reports the window
// unless ctx ended it
func (s *synthetic) readWindow(ctx context.Context, r timeReader, openErr error) {
	wctx, cancel := context.WithTimeout(ctx, s.window)
	defer cancel()
	sc := &fbclock.StatsCollector{}
	if openErr != nil {
		// one open a window: the client library prints every failed open to stderr
		sc.Update(nil, openErr)
		<-wctx.Done()
	} else {
		sample(wctx, r, s.requests, s.window, sc)
	}
	if ctx.Err() == nil {
		s.report(sc)
	}
}

// sample reads r requests times spread evenly over window until ctx is done; a read ending after that is not counted
func sample(ctx context.Context, r timeReader, requests int64, window time.Duration, sc *fbclock.StatsCollector) {
	tick := time.NewTicker(window / time.Duration(requests))
	defer tick.Stop()
	for i := range requests {
		if i > 0 {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
		tt, err := r.GetTime()
		if ctx.Err() != nil {
			return
		}
		sc.Update(tt, err)
	}
}

// report sets the window's stats under synthetic.ntp with ptpcheck's names
func (s *synthetic) report(sc *fbclock.StatsCollector) {
	st := sc.Stats()
	if st.Errors > 0 {
		log.Warningf("fbclock synthetic: %d of %d reads failed: %v", st.Errors, st.Requests, sc.ErrorCauses())
	}
	counters := map[string]int64{}
	// NTP windows are ms wide
	for name, v := range st.Metrics(true) {
		counters[fmt.Sprintf("synthetic.ntp.%s.%d", name, int(s.window.Seconds()))] = v
	}
	// in one go, so a scrape never pairs one window's requests with another's errors
	s.stats.SetCounters(counters)
}
