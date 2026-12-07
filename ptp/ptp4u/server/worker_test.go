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

package server

import (
	"context"
	"errors"
	"math"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	ptp "github.com/facebook/time/ptp/protocol"
	"github.com/facebook/time/ptp/ptp4u/stats"
	"github.com/facebook/time/timestamp"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestWorkerQueue(t *testing.T) {
	c := &Config{
		clockIdentity: ptp.ClockIdentity(1234),
		StaticConfig: StaticConfig{
			TimestampType: timestamp.SW,
			Interface:     "lo",
		},
	}

	st := stats.NewJSONStats(1, 1)
	go st.Start(0)
	time.Sleep(time.Millisecond)
	q := make(chan *SubscriptionClient)
	sq := make(chan *SubscriptionClient)

	w := &sendWorker{
		id:             0,
		queue:          q,
		signalingQueue: sq,
		stats:          st,
		config:         c,
	}

	go w.Start()

	interval := time.Millisecond
	expire := time.Now().Add(time.Millisecond)
	sa := netip.MustParseAddrPort("127.0.0.1:123")

	scA := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageAnnounce, c, interval, expire)
	for range 10 {
		w.queue <- scA
	}

	scS := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageSync, c, interval, expire)
	for range 10 {
		w.queue <- scS
	}

	scDR := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageDelayResp, c, interval, expire)
	for range 10 {
		w.queue <- scDR
	}

	scSig := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageSignaling, c, interval, expire)
	for range 10 {
		w.signalingQueue <- scSig
	}

	// Just for fun add signaling into a subscription queue to make sure we discard it.
	w.queue <- scSig

	require.Equal(t, 0, len(w.queue))
	require.Equal(t, 0, len(w.signalingQueue))
}

// skipWithoutTSOptID skips on kernels before 6.13: their sendmsg rejects the SCM_TS_OPT_ID control message
// every Sync carries with EINVAL, so the worker never sends one and the test could only time out
func skipWithoutTSOptID(tb testing.TB) {
	tb.Helper()
	fd := loopbackSocket(tb)
	defer unix.Close(fd)
	require.NoError(tb, timestamp.EnableSWTimestamps(fd))
	self, err := unix.Getsockname(fd)
	require.NoError(tb, err)
	soob := make([]byte, unix.CmsgSpace(timestamp.SizeofSeqID))
	timestamp.SeqIDSocketControlMessage(0, soob)
	err = unix.Sendmsg(fd, []byte{0}, soob, self, 0)
	if errors.Is(err, unix.EINVAL) {
		tb.Skip("kernel lacks SCM_TS_OPT_ID (Linux 6.13 or newer), which ptp4u needs to send a Sync")
	}
	require.NoError(tb, err)
}

// startSendWorker starts a software-stamping worker on loopback, returns it, a client socket and its subscription
func startSendWorker(tb testing.TB, st ptp.MessageType) (*sendWorker, *SubscriptionClient, int) {
	tb.Helper()
	skipWithoutTSOptID(tb)
	c := &Config{
		clockIdentity: ptp.ClockIdentity(1234),
		StaticConfig: StaticConfig{
			TimestampType: timestamp.SW,
			Interface:     "lo",
			IP:            net.ParseIP("127.0.0.1"),
			QueueSize:     10,
		},
		DynamicConfig: DynamicConfig{UTCOffset: 37 * time.Second},
	}
	w := newSendWorker(0, c, stats.NewJSONStats(1, 1))
	done := make(chan struct{})
	go func() {
		w.Start()
		close(done)
	}()
	tb.Cleanup(func() {
		// later tests write the TX timestamp settings this worker reads
		close(w.queue)
		<-done
	})

	// reads block with no timeout like the server's, so the kernel restarts reads that signals interrupt
	clientFD := loopbackSocket(tb)
	tb.Cleanup(func() { unix.Close(clientFD) })
	clientSA, err := unix.Getsockname(clientFD)
	require.NoError(tb, err)
	clientAddr := timestamp.SockaddrToAddrPort(clientSA)
	sc := NewSubscriptionClient(w.queue, w.signalingQueue, clientAddr, clientAddr, st, c, time.Second,
		time.Now().Add(time.Hour))
	return w, sc, clientFD
}

// sendAndAwait queues sc and fails fast unless the worker sends its n-th st, so reads after it never block
func sendAndAwait(tb testing.TB, w *sendWorker, sc *SubscriptionClient, st ptp.MessageType, n int64) {
	tb.Helper()
	w.queue <- sc
	js := w.stats.(*stats.JSONStats)
	require.Eventually(tb, func() bool { return js.TX[st].Load() == n }, time.Second, time.Millisecond,
		"the worker must send the %s", st)
}

// sendWorkerDelayReq returns a worker that already answered one DELAY_REQ, failing fast if it cannot send
func sendWorkerDelayReq(tb testing.TB) (*sendWorker, *SubscriptionClient, int) {
	tb.Helper()
	w, sc, clientFD := startSendWorker(tb, ptp.MessageDelayReq)
	sendAndAwait(tb, w, sc, ptp.MessageAnnounce, 1)
	buf := make([]byte, timestamp.PayloadSizeBytes)
	for range 2 { // sync, announce
		_, err := unix.Read(clientFD, buf)
		require.NoError(tb, err)
	}
	return w, sc, clientFD
}

// TestSendWorkerTwoStep checks the message after a Sync carries the TX timestamp tagged with the Sync's sequence ID
func TestSendWorkerTwoStep(t *testing.T) {
	for _, st := range []ptp.MessageType{ptp.MessageSync, ptp.MessageDelayReq} {
		t.Run(st.String(), func(t *testing.T) {
			w, sc, clientFD := startSendWorker(t, st)
			js := w.stats.(*stats.JSONStats)
			offset := w.config.UTCOffset
			buf := make([]byte, timestamp.PayloadSizeBytes)
			// the kernel tags an untagged send with the socket's send count, which these never match
			seqs := []uint16{1000, 1001, 1002}
			second := ptp.MessageFollowUp
			if st == ptp.MessageDelayReq {
				seqs = []uint16{1000, 7, math.MaxUint16}
				second = ptp.MessageAnnounce
			}
			sc.sequenceID = seqs[0]
			for i, seq := range seqs {
				if st == ptp.MessageDelayReq {
					sc.UpdateSyncDelayReq(time.Now(), seq)
					sc.UpdateAnnounceDelayReq(0, seq)
				}
				before := time.Now()
				sendAndAwait(t, w, sc, second, int64(i+1))

				n, err := unix.Read(clientFD, buf)
				require.NoError(t, err)
				sync := &ptp.SyncDelayReq{}
				require.NoError(t, ptp.FromBytes(buf[:n], sync))
				require.Equal(t, ptp.MessageSync, sync.MessageType())
				require.Equal(t, seq, sync.SequenceID)

				n, err = unix.Read(clientFD, buf)
				require.NoError(t, err)
				var hdr *ptp.Header
				var txTS time.Time
				if st == ptp.MessageSync {
					followup := &ptp.FollowUp{}
					require.NoError(t, ptp.FromBytes(buf[:n], followup))
					hdr, txTS = &followup.Header, followup.PreciseOriginTimestamp.Time()
				} else {
					announce := &ptp.Announce{}
					require.NoError(t, ptp.FromBytes(buf[:n], announce))
					hdr, txTS = &announce.Header, announce.OriginTimestamp.Time()
				}
				require.Equal(t, second, hdr.MessageType())
				require.Equal(t, seq, hdr.SequenceID)
				require.WithinRange(t, txTS, before.Add(offset), time.Now().Add(offset),
					"software TX timestamps go out in TAI")
			}
			require.Zero(t, js.TXTSMissing.Load())
			require.Equal(t, int64(len(seqs)), js.TX[ptp.MessageSync].Load())
		})
	}
}

// TestSendWorkerFailedSync checks a Sync that cannot be sent, or whose TX timestamp never comes, is logged and
// answered no further, and the worker goes on to serve the next client
func TestSendWorkerFailedSync(t *testing.T) {
	orig := timestamp.AttemptsTXTS
	t.Cleanup(func() { timestamp.AttemptsTXTS = orig })
	hooks := log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(hooks) })
	logs := logtest.NewGlobal()

	w, sc, clientFD := startSendWorker(t, ptp.MessageDelayReq)
	js := w.stats.(*stats.JSONStats)
	buf := make([]byte, timestamp.PayloadSizeBytes)

	// sendmsg rejects an IPv6 destination on the worker's IPv4 socket
	v6 := netip.MustParseAddrPort("[::1]:9")
	unsendable := NewSubscriptionClient(w.queue, w.signalingQueue, v6, v6, ptp.MessageDelayReq, w.config, time.Second,
		time.Now().Add(time.Hour))
	// with no attempts left the Sync that does go out is never matched with its TX timestamp
	timestamp.AttemptsTXTS = 0
	sc.UpdateSyncDelayReq(time.Now(), 1)
	w.queue <- unsendable
	w.queue <- sc
	require.Eventually(t, func() bool { return js.TXTSMissing.Load() == 1 }, time.Second, time.Millisecond)
	timestamp.AttemptsTXTS = orig

	sc.UpdateSyncDelayReq(time.Now(), 2)
	sc.UpdateAnnounceDelayReq(0, 2)
	before := time.Now()
	sendAndAwait(t, w, sc, ptp.MessageAnnounce, 1)

	got := make([]ptp.Header, 0, 3)
	announce := &ptp.Announce{}
	for range 3 {
		n, err := unix.Read(clientFD, buf)
		require.NoError(t, err)
		h := ptp.Header{}
		require.NoError(t, ptp.FromBytes(buf[:n], &h))
		got = append(got, h)
		if h.MessageType() == ptp.MessageAnnounce {
			require.NoError(t, ptp.FromBytes(buf[:n], announce))
		}
	}
	require.Equal(t, []ptp.MessageType{ptp.MessageSync, ptp.MessageSync, ptp.MessageAnnounce},
		[]ptp.MessageType{got[0].MessageType(), got[1].MessageType(), got[2].MessageType()},
		"the Sync without a TX timestamp gets no Announce")
	require.Equal(t, []uint16{1, 2, 2}, []uint16{got[0].SequenceID, got[1].SequenceID, got[2].SequenceID})
	offset := w.config.UTCOffset
	require.WithinRange(t, announce.OriginTimestamp.Time(), before.Add(offset), time.Now().Add(offset),
		"the first Sync's TX timestamp, still queued, must not be taken for the second's")
	require.Equal(t, int64(2), js.TX[ptp.MessageSync].Load(), "the unsendable Sync must not count as sent")
	require.Equal(t, int64(1), js.TXTSMissing.Load())

	var warnings []string
	for _, e := range logs.AllEntries() {
		if e.Level == log.WarnLevel {
			warnings = append(warnings, e.Message)
		}
	}
	for _, prefix := range []string{"sending sync: ", "reading sync TX timestamp: "} {
		require.True(t, slices.ContainsFunc(warnings, func(m string) bool { return strings.HasPrefix(m, prefix) }),
			"no warning starting with %q in %q", prefix, warnings)
	}
}

func BenchmarkSendWorkerDelayReq(b *testing.B) {
	w, sc, clientFD := sendWorkerDelayReq(b)
	buf := make([]byte, timestamp.PayloadSizeBytes)

	b.ReportAllocs()
	for b.Loop() {
		w.queue <- sc
		_, _ = unix.Read(clientFD, buf) // sync
		_, _ = unix.Read(clientFD, buf) // announce
	}
}

func TestWithPort(t *testing.T) {
	require.Equal(t, netip.MustParseAddrPort("[fe80::1%7]:320"), withPort(netip.MustParseAddrPort("[fe80::1%7]:4242"), 320))
	require.False(t, withPort(netip.MustParseAddrPort("10.0.0.1:1"), 1<<16).IsValid())
}

func TestFindSubscription(t *testing.T) {
	c := &Config{
		clockIdentity: ptp.ClockIdentity(1234),
		StaticConfig: StaticConfig{
			TimestampType: timestamp.SW,
		},
	}

	w := &sendWorker{
		id:      0,
		queue:   make(chan *SubscriptionClient),
		clients: make(map[ptp.MessageType]map[ptp.PortIdentity]*SubscriptionClient),
	}

	sa := netip.MustParseAddrPort("127.0.0.1:123")
	sc := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageAnnounce, c, time.Millisecond, time.Now().Add(time.Second))

	sp := ptp.PortIdentity{
		PortNumber:    1,
		ClockIdentity: ptp.ClockIdentity(1234),
	}

	w.RegisterSubscription(sp, ptp.MessageAnnounce, sc)

	sub := w.FindSubscription(sp, ptp.MessageAnnounce)
	require.Equal(t, sc, sub)
}

func TestFindClients(t *testing.T) {
	c := &Config{
		clockIdentity: ptp.ClockIdentity(1234),
		StaticConfig: StaticConfig{
			TimestampType: timestamp.SW,
		},
	}

	w := &sendWorker{
		id:      0,
		queue:   make(chan *SubscriptionClient),
		clients: make(map[ptp.MessageType]map[ptp.PortIdentity]*SubscriptionClient),
	}

	sa := netip.MustParseAddrPort("127.0.0.1:123")
	sc := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageAnnounce, c, time.Millisecond, time.Now().Add(time.Second))

	sp := ptp.PortIdentity{
		PortNumber:    1,
		ClockIdentity: ptp.ClockIdentity(1234),
	}

	w.RegisterSubscription(sp, ptp.MessageAnnounce, sc)

	cli := w.FindClients(ptp.MessageAnnounce)

	require.Equal(t, sc, cli[sp])
}

func TestInventoryClients(t *testing.T) {
	clipi1 := ptp.PortIdentity{
		PortNumber:    1,
		ClockIdentity: ptp.ClockIdentity(1234),
	}
	clipi2 := ptp.PortIdentity{
		PortNumber:    1,
		ClockIdentity: ptp.ClockIdentity(5678),
	}
	c := &Config{
		clockIdentity: ptp.ClockIdentity(1234),
		StaticConfig: StaticConfig{
			QueueSize: 100, // Making sure subscriptions aren't blocked
		},
	}

	st := stats.NewJSONStats(1, 1)
	go st.Start(0)
	time.Sleep(10 * time.Millisecond)

	w := newSendWorker(0, c, st)

	sa := netip.MustParseAddrPort("127.0.0.1:123")
	scS1 := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageSync, c, 10*time.Millisecond, time.Now().Add(time.Minute))
	w.RegisterSubscription(clipi1, ptp.MessageSync, scS1)
	go scS1.Start(context.Background())
	time.Sleep(10 * time.Millisecond)

	w.inventoryClients()
	require.Equal(t, 1, len(w.clients))

	scA1 := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageAnnounce, c, 10*time.Millisecond, time.Now().Add(time.Minute))
	w.RegisterSubscription(clipi1, ptp.MessageAnnounce, scA1)
	go scA1.Start(context.Background())
	time.Sleep(10 * time.Millisecond)

	w.inventoryClients()
	require.Equal(t, 2, len(w.clients))

	scS2 := NewSubscriptionClient(w.queue, w.signalingQueue, sa, sa, ptp.MessageSync, c, 10*time.Millisecond, time.Now().Add(time.Minute))
	w.RegisterSubscription(clipi2, ptp.MessageSync, scS2)
	go scS2.Start(context.Background())
	time.Sleep(10 * time.Millisecond)

	w.inventoryClients()
	require.Equal(t, 2, len(w.clients[ptp.MessageSync]))

	// Shutting down
	scS1.SetExpire(time.Now())
	time.Sleep(50 * time.Millisecond)
	w.inventoryClients()
	require.Equal(t, 1, len(w.clients[ptp.MessageSync]))

	scA1.SetExpire(time.Now())
	time.Sleep(50 * time.Millisecond)
	w.inventoryClients()
	require.Equal(t, 0, len(w.clients[ptp.MessageAnnounce]))

	scS2.Stop()
	time.Sleep(50 * time.Millisecond)
	w.inventoryClients()
	require.Equal(t, 0, len(w.clients[ptp.MessageSync]))
}
