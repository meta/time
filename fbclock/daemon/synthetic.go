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

// synthetic reads fbclock window after window, as `ptpcheck fbclock` does for the fbagent collectors,
// and reports each window in the daemon's stats
type synthetic struct {
	source   fbclock.Sources
	v3       bool
	requests int64
	window   time.Duration
	stats    stats.Server
}

// synthetics is one synthetic per source this host writes: ptp reads v3 when it is written, else v2,
// and only v3 has the ntp section
func (s *Daemon) synthetics() []*synthetic {
	var out []*synthetic
	if s.sources&fbclock.SourcePTP != 0 && (s.cfg.EnableDataV2 || s.cfg.EnableDataV3) {
		out = append(out, s.newSynthetic(fbclock.SourcePTP, s.cfg.EnableDataV3))
	}
	if s.sources&fbclock.SourceNTP != 0 && s.cfg.EnableDataV3 {
		out = append(out, s.newSynthetic(fbclock.SourceNTP, true))
	}
	return out
}

// newSynthetic reads at the fbagent collectors' rate: 10000 reads a minute
func (s *Daemon) newSynthetic(source fbclock.Sources, v3 bool) *synthetic {
	return &synthetic{source: source, v3: v3, requests: 10000, window: time.Minute, stats: s.stats}
}

func (s *synthetic) run(ctx context.Context) {
	for ctx.Err() == nil {
		s.readWindow(ctx)
	}
}

// readWindow opens fbclock, reads it for one window and reports the window, unless ctx ended it
func (s *synthetic) readWindow(ctx context.Context) {
	wctx, cancel := context.WithTimeout(ctx, s.window)
	defer cancel()
	sc := &fbclock.StatsCollector{}
	clock, err := s.open()
	if err != nil {
		// one open a window: the client library prints every failed open to stderr
		sc.Update(nil, err)
		<-wctx.Done()
	} else {
		sample(wctx, clock, s.requests, s.window, sc)
		if err := clock.Close(); err != nil {
			log.Warningf("fbclock synthetic %v: %v", s.source, err)
		}
	}
	if ctx.Err() == nil {
		s.report(sc)
	}
}

func (s *synthetic) open() (*fbclock.FBClock, error) {
	if s.v3 {
		return fbclock.NewFBClockV3(fbclock.Options{Sources: s.source})
	}
	return fbclock.NewFBClockV2WithOptions(fbclock.Options{Sources: s.source})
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

// report sets the window's stats with the names ptpcheck sends to ODS, under synthetic.<source>
func (s *synthetic) report(sc *fbclock.StatsCollector) {
	st := sc.Stats()
	if st.Errors > 0 {
		log.Warningf("fbclock synthetic %v: %d of %d reads failed: %v", s.source, st.Errors, st.Requests, sc.ErrorCauses())
	}
	counters := map[string]int64{
		"wou_ns.avg":   st.WOUAvg,
		"wou_ns.max":   st.WOUMax,
		"errors.sum":   st.Errors,
		"requests.sum": st.Requests,
	}
	// NTP windows are ms wide, PTP ones us
	if s.source == fbclock.SourceNTP {
		counters["wou_lt_1ms.sum"] = st.WOUlt1ms
		counters["wou_lt_10ms.sum"] = st.WOUlt10ms
		counters["wou_lt_100ms.sum"] = st.WOUlt100ms
		counters["wou_ge_100ms.sum"] = st.WOUge100ms
	} else {
		counters["wou_lt_10us.sum"] = st.WOUlt10us
		counters["wou_lt_100us.sum"] = st.WOUlt100us
		counters["wou_lt_1000us.sum"] = st.WOUlt1000us
		counters["wou_ge_1000us.sum"] = st.WOUge1000us
	}
	for name, v := range counters {
		s.stats.SetCounter(fmt.Sprintf("synthetic.%v.%s.%d", s.source, name, int(s.window.Seconds())), v)
	}
}
