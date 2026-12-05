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
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/facebook/time/ntp/ntske"
	ntp "github.com/facebook/time/ntp/protocol"
	"github.com/facebook/time/ntp/protocol/nts"
	"github.com/facebook/time/ntp/responder/checker"
	"github.com/facebook/time/ntp/responder/stats"
	"github.com/facebook/time/timestamp"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

const (
	// fuzzMaxUDPPayload is the maximum IPv4 UDP datagram payload size.
	fuzzMaxUDPPayload = 65507
	// fuzzUDPWriteCap caps datagrams sent over loopback in FuzzResponderUDP just
	// above maxPacketSizeBytes (1500) so oversized packets exercise the listener's
	// MTU read truncation without triggering EMSGSIZE on send.
	fuzzUDPWriteCap = maxPacketSizeBytes + 64
	fuzzIOTimeout   = 5 * time.Second
	fuzzProbeMagic  = uint32(0x50524f42) // "PROB"
)

// fuzzMasterKey is a deterministic 64-octet AES-SIV-CMAC-512 cookie sealing key
// shared between seed generation and the fuzz responder keystore, so checked-in
// and generated NTS seeds decrypt cleanly into the authenticator and cookie
// re-sealing paths.
var fuzzMasterKey = []byte{
	0x40, 0x41, 0x42, 0x43, 0x44, 0x45, 0x46, 0x47,
	0x48, 0x49, 0x4a, 0x4b, 0x4c, 0x4d, 0x4e, 0x4f,
	0x50, 0x51, 0x52, 0x53, 0x54, 0x55, 0x56, 0x57,
	0x58, 0x59, 0x5a, 0x5b, 0x5c, 0x5d, 0x5e, 0x5f,
	0x60, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66, 0x67,
	0x68, 0x69, 0x6a, 0x6b, 0x6c, 0x6d, 0x6e, 0x6f,
	0x70, 0x71, 0x72, 0x73, 0x74, 0x75, 0x76, 0x77,
	0x78, 0x79, 0x7a, 0x7b, 0x7c, 0x7d, 0x7e, 0x7f,
}

// seqReader yields a deterministic byte sequence for reproducible seed
// generation (keys, nonces, and unique identifiers).
type seqReader struct {
	next byte
}

func (r *seqReader) Read(p []byte) (int, error) {
	for i := range p {
		r.next++
		p[i] = r.next
	}
	return len(p), nil
}

// fuzzKeystore wraps an InMemoryKeystore seeded with fuzzMasterKey and maps
// sentinel key IDs (0 and MaxUint32) to expired/future errors so task.serve's
// full NTS cookie error-classification branch is reachable during fuzzing.
type fuzzKeystore struct {
	inner *ntske.InMemoryKeystore
}

func newFuzzKeystore(tb testing.TB, deterministicRand io.Reader) *fuzzKeystore {
	tb.Helper()
	ks, err := ntske.NewInMemoryKeystore(ntske.InMemoryKeystoreOptions{
		InitialKey: fuzzMasterKey,
		Rand:       deterministicRand,
	})
	require.NoError(tb, err)
	return &fuzzKeystore{inner: ks}
}

func (k *fuzzKeystore) SealCookie(aeadID ntp.AEADAlgorithm, c2s, s2c []byte) ([]byte, error) {
	return k.inner.SealCookie(aeadID, c2s, s2c)
}

func (k *fuzzKeystore) OpenCookie(cookie []byte) (ntp.AEADAlgorithm, []byte, []byte, error) {
	parsed, err := ntske.ParseCookie(cookie)
	if err != nil {
		return 0, nil, nil, err
	}
	switch parsed.KeyID {
	case 0:
		return 0, nil, nil, ntske.ErrCookieExpired
	case math.MaxUint32:
		return 0, nil, nil, ntske.ErrCookieFuture
	default:
		return k.inner.OpenCookie(cookie)
	}
}

func fuzzKeyLenFor(tb testing.TB, aeadID ntp.AEADAlgorithm) int {
	tb.Helper()
	switch aeadID {
	case ntp.AEADAES128GCMSIV:
		return 16
	case ntp.AEADAESSIVCMAC256:
		return 32
	case ntp.AEADAESSIVCMAC512:
		return 64
	default:
		tb.Fatalf("unsupported AEAD %d", aeadID)
		return 0
	}
}

func detBytes(r io.Reader, n int) []byte {
	b := make([]byte, n)
	_, _ = io.ReadFull(r, b)
	return b
}

// buildSeedNTSRequest constructs a deterministic valid NTS-protected NTPv4
// request using the production protocol and nts constructors.
func buildSeedNTSRequest(
	tb testing.TB,
	ks ntske.Keystore,
	rnd io.Reader,
	aeadID ntp.AEADAlgorithm,
	placeholders int,
) (req, s2c, uid []byte) {
	tb.Helper()
	keyLen := fuzzKeyLenFor(tb, aeadID)
	c2s := detBytes(rnd, keyLen)
	s2c = detBytes(rnd, keyLen)
	uid = detBytes(rnd, nts.MinUniqueIdentifierLen)

	cookie, err := ks.SealCookie(aeadID, c2s, s2c)
	require.NoError(tb, err)

	req, err = nts.BuildNTSRequest(ntp.Packet{
		Settings:   0x23, // LI=0, VN=4, Mode=3 (client)
		Poll:       4,
		TxTimeSec:  3900000000,
		TxTimeFrac: 0x12345678,
	}, nts.RequestParams{
		AEAD:         aeadID,
		C2S:          c2s,
		Cookie:       cookie,
		UniqueID:     uid,
		Placeholders: placeholders,
	})
	require.NoError(tb, err)
	return req, s2c, uid
}

// responderSeedPackets builds the full seed corpus for whole-responder fuzzing:
// valid plain NTP mode-3 packets, valid NTS-protected requests across all three
// supported AEADs, malformed/adversarial NTS packets, legacy RFC 5905 MAC
// packets, and foreign-protocol traffic seen on public UDP 123.
func responderSeedPackets(tb testing.TB) [][]byte {
	tb.Helper()
	rnd := &seqReader{next: 0x10}
	ks := newFuzzKeystore(tb, rnd)

	seeds := make([][]byte, 0, 48)

	// 1. Valid plain NTP mode-3 client packets across versions/leap indicators.
	for _, settings := range []uint8{0x23, 0x1b, 0xe3, 0x0b} {
		raw, err := (&ntp.Packet{
			Settings:   settings,
			Poll:       3,
			TxTimeSec:  3794210679,
			TxTimeFrac: 2718216404,
		}).Bytes()
		require.NoError(tb, err)
		seeds = append(seeds, raw)
	}

	// 2. Invalid header settings (server mode, control mode 6, private mode 7, VN=0/5, LI=1/2).
	for _, settings := range []uint8{0x24, 0x26, 0x27, 0x03, 0x2b, 0x63, 0xa3} {
		raw, err := (&ntp.Packet{Settings: settings}).Bytes()
		require.NoError(tb, err)
		seeds = append(seeds, raw)
	}

	// 3. Valid NTS-protected packets across all three AEAD algorithms (15, 17, 30)
	//    and varying placeholder counts (including 35 > maxResponseCookies=32).
	for _, aeadID := range []ntp.AEADAlgorithm{
		ntp.AEADAES128GCMSIV,
		ntp.AEADAESSIVCMAC256,
		ntp.AEADAESSIVCMAC512,
	} {
		for _, ph := range []int{0, 1, 2} {
			req, _, _ := buildSeedNTSRequest(tb, ks, rnd, aeadID, ph)
			seeds = append(seeds, req)
		}
	}
	overCapReq, _, _ := buildSeedNTSRequest(tb, ks, rnd, ntp.AEADAES128GCMSIV, 35)
	seeds = append(seeds, overCapReq)

	// 4. Valid NTS request with a trailing unauthenticated EF after the authenticator (RFC 8915 §5.7).
	baseReq, _, _ := buildSeedNTSRequest(tb, ks, rnd, ntp.AEADAESSIVCMAC512, 0)
	trailer, err := ntp.MarshalExtensionFields([]ntp.ExtensionField{
		{Type: 0x0500, Body: []byte{1, 2, 3, 4}},
	})
	require.NoError(tb, err)
	seeds = append(seeds, append(bytes.Clone(baseReq), trailer...))

	// 5. Valid NTS request carrying a reserved-type EF (0xF001) before the authenticator (RFC 8915 §5.4).
	{
		c2s := detBytes(rnd, 64)
		s2c := detBytes(rnd, 64)
		uid := detBytes(rnd, nts.MinUniqueIdentifierLen)
		cookie, err := ks.SealCookie(ntp.AEADAESSIVCMAC512, c2s, s2c)
		require.NoError(tb, err)
		hdr, err := (&ntp.Packet{Settings: 0x23}).Bytes()
		require.NoError(tb, err)
		known, err := ntp.MarshalExtensionFields([]ntp.ExtensionField{
			nts.NewUniqueIdentifier(uid),
			nts.NewCookie(cookie),
		})
		require.NoError(tb, err)
		reservedEF := []byte{0xf0, 0x01, 0x00, 0x08, 0xde, 0xad, 0xbe, 0xef}
		ad := append(append(append([]byte{}, hdr...), known...), reservedEF...)
		c2sAEAD, err := nts.NewAEAD(ntp.AEADAESSIVCMAC512, c2s)
		require.NoError(tb, err)
		auth, err := nts.SealAuthenticator(c2sAEAD, ad, nil)
		require.NoError(tb, err)
		authBytes, err := ntp.MarshalExtensionFields([]ntp.ExtensionField{auth})
		require.NoError(tb, err)
		seeds = append(seeds, append(ad, authBytes...))
	}

	// 6. Corrupted NTS requests: bad authenticator tag, bad cookie tag, expired KeyID=0,
	//    future KeyID=MaxUint32, unknown KeyID=99, short UniqueID, out-of-order EFs, missing auth.
	tamperedAuth := bytes.Clone(baseReq)
	tamperedAuth[len(tamperedAuth)-1] ^= 0xff
	seeds = append(seeds, tamperedAuth)

	// Cookie body begins after 48-byte header + 36-byte UID EF + 4-byte cookie EF header.
	cookieOff := ntp.PacketSizeBytes + ntp.ExtensionHeaderSize + nts.MinUniqueIdentifierLen + ntp.ExtensionHeaderSize
	for _, keyID := range []uint32{0, math.MaxUint32, 99} {
		mut := bytes.Clone(baseReq)
		binary.BigEndian.PutUint32(mut[cookieOff:cookieOff+4], keyID)
		seeds = append(seeds, mut)
	}
	tamperedCookie := bytes.Clone(baseReq)
	tamperedCookie[cookieOff+8] ^= 0x55
	seeds = append(seeds, tamperedCookie)

	hdr, err := (&ntp.Packet{Settings: 0x23}).Bytes()
	require.NoError(tb, err)
	malformedEFLists := [][]ntp.ExtensionField{
		// Cookie before UniqueID
		{nts.NewCookie(make([]byte, 68)), nts.NewUniqueIdentifier(make([]byte, 32))},
		// Short UniqueID
		{nts.NewUniqueIdentifier(make([]byte, 16)), nts.NewCookie(make([]byte, 68))},
		// Missing authenticator
		{nts.NewUniqueIdentifier(make([]byte, 32)), nts.NewCookie(make([]byte, 68))},
		// Missing cookie
		{nts.NewUniqueIdentifier(make([]byte, 32)), {Type: ntp.NTSAuthenticator, Body: make([]byte, 16)}},
		// Truncated authenticator body (nonceLen+cipherLen > body)
		{
			nts.NewUniqueIdentifier(make([]byte, 32)),
			nts.NewCookie(make([]byte, 68)),
			{Type: ntp.NTSAuthenticator, Body: []byte{0xff, 0xff, 0xff, 0xff}},
		},
		// Non-NTS extension field only
		{{Type: 0x0500, Body: []byte{0, 0, 0, 0}}},
	}
	for _, efs := range malformedEFLists {
		efBytes, err := ntp.MarshalExtensionFields(efs)
		require.NoError(tb, err)
		seeds = append(seeds, append(bytes.Clone(hdr), efBytes...))
	}

	// 7. Plain NTP + legacy RFC 5905 MAC trailers (CryptoNAK, MD5, SHA-1).
	seeds = append(seeds,
		append(bytes.Clone(hdr), 0x00, 0x00, 0x00, 0x00),
		append(bytes.Clone(hdr), append([]byte{0x00, 0x00, 0x00, 0x01}, bytes.Repeat([]byte{0xab}, 16)...)...),
		append(bytes.Clone(hdr), append([]byte{0x00, 0x00, 0x00, 0x18}, bytes.Repeat([]byte{0xcd}, 20)...)...),
	)

	// 8. Truncated packets and foreign-protocol probes seen on internet-facing UDP 123.
	seeds = append(seeds,
		[]byte{},
		[]byte{0x23},
		bytes.Repeat([]byte{0x23}, ntp.PacketSizeBytes-1),
		// TLS ClientHello record prefix
		[]byte{
			0x16, 0x03, 0x01, 0x00, 0x2f, 0x01, 0x00, 0x00, 0x2b, 0x03, 0x03,
			0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a,
			0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15,
			0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f, 0x00,
			0x00, 0x02, 0x13, 0x01, 0x01, 0x00, 0x00, 0x00,
		},
		// HTTP/1.1 request
		[]byte("GET / HTTP/1.1\r\nHost: time1.facebook.com\r\nUser-Agent: probe\r\n\r\n"),
		// SSH banner
		[]byte("SSH-2.0-OpenSSH_9.6\r\n"),
		// DNS query header
		[]byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	)

	return seeds
}

func silenceLogrus(tb testing.TB) {
	tb.Helper()
	prevOut := log.StandardLogger().Out
	prevLvl := log.GetLevel()
	log.SetOutput(io.Discard)
	log.SetLevel(log.PanicLevel)
	tb.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetLevel(prevLvl)
	})
}

// TestResponderFuzzSeedCorpusValid verifies the seed generator exercises valid
// end-to-end NTS exchanges across all three supported AEADs (15, 17, 30) with
// the deterministic fixture keystore.
func TestResponderFuzzSeedCorpusValid(t *testing.T) {
	ks := newFuzzKeystore(t, nil)
	rnd := &seqReader{next: 0x10}
	seedKS := newFuzzKeystore(t, rnd)

	for _, aeadID := range []ntp.AEADAlgorithm{
		ntp.AEADAES128GCMSIV,
		ntp.AEADAESSIVCMAC256,
		ntp.AEADAESSIVCMAC512,
	} {
		reqBytes, s2c, uid := buildSeedNTSRequest(t, seedKS, rnd, aeadID, 2)
		req := &ntp.Packet{}
		require.NoError(t, req.UnmarshalBinary(reqBytes))
		require.True(t, req.ValidSettingsFormat())
		require.True(t, ntp.HasNTSField(req.ExtensionFields))

		resp := &ntp.Packet{Settings: 0x24}
		require.NoError(t, processNTSRequest(ks, req, resp))
		respBytes, err := resp.Bytes()
		require.NoError(t, err)

		_, cookies, err := nts.VerifyNTSResponse(respBytes, aeadID, s2c, uid)
		require.NoError(t, err)
		require.Len(t, cookies, 3)
	}

	seeds := responderSeedPackets(t)
	require.GreaterOrEqual(t, len(seeds), 30)
}

// FuzzResponderServe drives raw UDP payload bytes synchronously through the
// responder's complete packet-processing pipeline: UnmarshalBinary (header +
// extension-field framing + legacy MAC split) -> task.serve (settings/mode
// check -> response header fill -> HasNTSField dispatch -> processNTSRequest ->
// cookie open/decrypt -> AEAD authenticator verify -> fresh cookie sealing ->
// response Bytes() -> Sendto to a loopback sink).
func FuzzResponderServe(f *testing.F) {
	silenceLogrus(f)

	ks := newFuzzKeystore(f, nil)
	st := &stats.JSONStats{}

	// Loopback TX + draining sink socket so task.serve exercises unix.Sendto
	// without touching host interfaces or filling kernel buffers.
	txConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	require.NoError(f, err)
	f.Cleanup(func() { _ = txConn.Close() })

	connFd, err := timestamp.ConnFd(txConn)
	require.NoError(f, err)
	connFd, err = unix.Dup(connFd)
	require.NoError(f, err)
	f.Cleanup(func() { _ = unix.Close(connFd) })

	sinkConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	require.NoError(f, err)
	f.Cleanup(func() { _ = sinkConn.Close() })
	sinkAddr := sinkConn.LocalAddr().(*net.UDPAddr).AddrPort()

	go func() {
		drain := make([]byte, maxPacketSizeBytes)
		for {
			if _, err := sinkConn.Read(drain); err != nil {
				return
			}
		}
	}()

	srv := &Server{
		Config: Config{
			Stratum:  1,
			RefID:    "ATOM",
			Keystore: ks,
		},
	}
	// Reuse one response Packet and SockaddrBuf across iterations, matching startWorker.
	response := &ntp.Packet{}
	srv.fillStaticHeaders(response)
	var dst timestamp.SockaddrBuf
	fixedRx := time.Unix(1796400000, 0)

	for _, s := range responderSeedPackets(f) {
		f.Add(s)
	}

	f.Fuzz(func(_ *testing.T, data []byte) {
		if len(data) > fuzzMaxUDPPayload {
			data = data[:fuzzMaxUDPPayload]
		}
		req := &ntp.Packet{}
		if err := req.UnmarshalBinary(data); err != nil {
			return
		}
		tsk := task{
			connFd:   connFd,
			addr:     sinkAddr,
			received: fixedRx,
			request:  req,
			keystore: ks,
			stats:    st,
		}
		tsk.serve(response, &dst, 0)
	})
}

// FuzzResponderUDP drives a live loopback UDP responder (startListener with
// kernel SW RX timestamping + startWorker + NTS fixture keystore) with raw
// fuzzed datagrams, then verifies liveness with a tagged plain-NTP probe.
func FuzzResponderUDP(f *testing.F) {
	silenceLogrus(f)

	ks := newFuzzKeystore(f, nil)
	const workers = 2
	s := &Server{
		Checker: &checker.SimpleChecker{
			ExpectedListeners: 1,
			ExpectedWorkers:   workers,
		},
		Stats: &stats.JSONStats{},
		tasks: make(chan task, workers*2),
		Config: Config{
			Workers:       workers,
			Stratum:       1,
			RefID:         "ATOM",
			TimestampType: timestamp.SWRX,
			Iface:         "lo",
			Keystore:      ks,
		},
	}
	for range workers {
		go s.startWorker()
	}

	listenConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	require.NoError(f, err)
	f.Cleanup(func() { _ = listenConn.Close() })
	require.NoError(f, listenConn.SetReadBuffer(1024*1024))
	require.NoError(f, listenConn.SetWriteBuffer(1024*1024))

	go s.startListener(listenConn)

	deadline := time.Now().Add(fuzzIOTimeout)
	for s.Checker.Check() != nil {
		if time.Now().After(deadline) {
			f.Fatalf("responder failed to start: %v", s.Checker.Check())
		}
		time.Sleep(10 * time.Millisecond)
	}

	clientConn, err := net.DialUDP("udp4", nil, listenConn.LocalAddr().(*net.UDPAddr))
	require.NoError(f, err)
	f.Cleanup(func() { _ = clientConn.Close() })

	for _, s := range responderSeedPackets(f) {
		f.Add(s)
	}

	var probeSeq atomic.Uint32
	readBuf := make([]byte, maxPacketSizeBytes)

	f.Fuzz(func(t *testing.T, data []byte) {
		payload := data
		if len(payload) > fuzzUDPWriteCap {
			payload = payload[:fuzzUDPWriteCap]
		}
		_, err := clientConn.Write(payload)
		require.NoError(t, err)

		seq := probeSeq.Add(1)
		probeBytes, err := (&ntp.Packet{
			Settings:   0x23,
			TxTimeSec:  fuzzProbeMagic,
			TxTimeFrac: seq,
		}).Bytes()
		require.NoError(t, err)

		for range int(fuzzIOTimeout / time.Second) {
			_, err = clientConn.Write(probeBytes)
			require.NoError(t, err)
			if readProbeReply(t, clientConn, readBuf, fuzzProbeMagic, seq) {
				require.NoError(t, s.Checker.Check())
				return
			}
		}
		t.Fatalf("responder stopped answering NTP probes over UDP")
	})
}

// readProbeReply drains replies for up to one second until the reply matching
// (wantSec, wantFrac) arrives, discarding any reply to the fuzzed datagram.
func readProbeReply(t *testing.T, conn *net.UDPConn, buf []byte, wantSec, wantFrac uint32) bool {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		require.NoError(t, conn.SetReadDeadline(deadline))
		n, err := conn.Read(buf)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
			return false
		}
		require.NoError(t, err)
		if n != ntp.PacketSizeBytes {
			continue
		}
		// OrigTimeSec sits at bytes 24..28, OrigTimeFrac at 28..32.
		if binary.BigEndian.Uint32(buf[24:28]) == wantSec &&
			binary.BigEndian.Uint32(buf[28:32]) == wantFrac &&
			buf[0]&0x07 == 4 {
			return true
		}
	}
}
