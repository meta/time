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
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/facebook/time/fbclock"
	"github.com/facebook/time/fbclock/stats"
	"github.com/stretchr/testify/require"
)

var syntheticSample = &fbclock.TrueTime{Earliest: time.Unix(0, 1000), Latest: time.Unix(0, 3000)}

// testReader takes delay for each read, then fails with err or returns the sample
type testReader struct {
	delay time.Duration
	err   error
}

func (r testReader) GetTime() (*fbclock.TrueTime, error) {
	time.Sleep(r.delay)
	if r.err != nil {
		return nil, r.err
	}
	return syntheticSample, nil
}

func TestSample(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		sc := &fbclock.StatsCollector{}
		sample(t.Context(), testReader{}, 3, time.Minute, sc)
		// reads at 0, 20 and 40 s
		require.Equal(t, 40*time.Second, time.Since(start))
		st := sc.Stats()
		require.Equal(t, int64(3), st.Requests)
		require.Equal(t, int64(0), st.Errors)
		require.Equal(t, int64(2000), st.WOUAvg)
		require.Equal(t, int64(3), st.WOUlt1ms)
	})
}

func TestSampleErrors(t *testing.T) {
	sc := &fbclock.StatsCollector{}
	sample(t.Context(), testReader{err: errors.New("no data from daemon")}, 2, time.Millisecond, sc)
	require.Equal(t, int64(2), sc.Stats().Errors)
	require.Equal(t, map[string]int64{"no data from daemon": 2}, sc.ErrorCauses())
}

// Reads that end after the deadline are not counted: 25 s reads end at 25, 50 and 75 s
func TestSampleStopsAtDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		sc := &fbclock.StatsCollector{}
		sample(ctx, testReader{delay: 25 * time.Second}, 3, time.Minute, sc)
		require.Equal(t, int64(2), sc.Stats().Requests)
	})
}

func TestSampleStopsWithContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		sc := &fbclock.StatsCollector{}
		done := make(chan struct{})
		go func() {
			sample(ctx, testReader{}, 2, 2*time.Hour, sc)
			close(done)
		}()
		// the first read is done and sample waits an hour for the second
		synctest.Wait()
		cancel()
		<-done
		require.Equal(t, int64(1), sc.Stats().Requests)
	})
}

func TestSyntheticReadWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := stats.NewStats()
		(&synthetic{requests: 3, window: time.Minute, stats: st}).readWindow(t.Context(), testReader{}, nil)
		require.Equal(t, int64(3), st.Get()["synthetic.ntp.requests.sum.60"])
		require.Equal(t, int64(0), st.Get()["synthetic.ntp.errors.sum.60"])
	})
}

// A failed open is one failed request, reported once the window is over
func TestSyntheticReadWindowFailedOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := stats.NewStats()
		start := time.Now()
		(&synthetic{requests: 3, window: time.Minute, stats: st}).readWindow(t.Context(), nil, errors.New("open failed"))
		require.Equal(t, time.Minute, time.Since(start))
		require.Equal(t, int64(1), st.Get()["synthetic.ntp.requests.sum.60"])
		require.Equal(t, int64(1), st.Get()["synthetic.ntp.errors.sum.60"])
	})
}

// A window cut short by the daemon stopping is not reported
func TestSyntheticReadWindowCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		st := stats.NewStats()
		(&synthetic{requests: 3, window: time.Minute, stats: st}).readWindow(ctx, testReader{}, nil)
		require.Empty(t, st.Get())
	})
}

func TestSyntheticReport(t *testing.T) {
	sc := &fbclock.StatsCollector{}
	sc.Update(syntheticSample, nil)
	sc.Update(nil, errors.New("no data from daemon"))
	st := stats.NewStats()
	(&synthetic{window: time.Minute, stats: st}).report(sc)
	require.Equal(t, map[string]int64{
		"synthetic.ntp.wou_ns.avg.60":       2000,
		"synthetic.ntp.wou_ns.max.60":       2000,
		"synthetic.ntp.errors.sum.60":       1,
		"synthetic.ntp.requests.sum.60":     2,
		"synthetic.ntp.wou_lt_1ms.sum.60":   1,
		"synthetic.ntp.wou_lt_10ms.sum.60":  0,
		"synthetic.ntp.wou_lt_100ms.sum.60": 0,
		"synthetic.ntp.wou_ge_100ms.sum.60": 0,
	}, st.Get())
}
