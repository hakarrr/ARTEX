package enrich

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/artex/intercept"

	"github.com/miekg/dns"
)

// waitFor polls cond until it holds, and fails the test with msg when the
// deadline passes first.
func waitFor(t *testing.T, d time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(msg)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// gateOffScope is a target scope whose gate is off: it approves every target, so
// a lookup or a probe under it is admitted rather than refused.
func gateOffScope() context.Context {
	return intercept.WithTargetScope(context.Background(), intercept.TargetScope{TaskID: "1"})
}

// countingDNS is a local resolver that counts the queries per name and answers
// none, so the engine writes nothing.
type countingDNS struct {
	mu   sync.Mutex
	seen map[string]int
}

func (c *countingDNS) queries(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seen[name]
}

func newCountingDNS(t *testing.T) (*Engine, *countingDNS) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &countingDNS{seen: map[string]int{}}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if len(r.Question) > 0 {
			c.mu.Lock()
			c.seen[strings.TrimSuffix(strings.ToLower(r.Question[0].Name), ".")]++
			c.mu.Unlock()
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	t.Setenv(dnsResolversEnv, pc.LocalAddr().String())
	e := New(nil, nil, 1)
	t.Cleanup(e.Close)
	return e, c
}

// countingTransport counts the requests that reached the transport, so a test can
// tell a probe that was attempted from one the cooldown dropped.
type countingTransport struct {
	base http.RoundTripper
	n    atomic.Int32
}

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return c.base.RoundTrip(r)
}

func (c *countingTransport) attempts() int { return int(c.n.Load()) }

// countingEngine is an engine whose probes are counted and whose asset writes go
// to a dead store (they fail, which the probe discards).
func countingEngine(t *testing.T) (*Engine, *countingTransport) {
	t.Helper()
	e := New(deadAssetStore(t), nil, 1)
	t.Cleanup(e.Close)
	ct := &countingTransport{base: e.client.Transport}
	e.client = &http.Client{Transport: ct, Timeout: httpTimeout}
	return e, ct
}

// A domain the target gate refuses is not looked up, and that refusal must not
// hold the cooldown: the retry the gate asks for once the target is approved is
// the very next request, and the previous attempt's window dropped it.
func TestRefusedLookupDoesNotHoldTheCooldown(t *testing.T) {
	e, dnsSrv := newCountingDNS(t)

	// The first request carries no target scope, so the gate refuses it; the
	// second asks for the same asset under a scope that approves it. One worker
	// takes them in order.
	e.ResolveDomain(context.Background(), 11, "retry-after-approval.example")
	e.ResolveDomain(gateOffScope(), 11, "retry-after-approval.example")

	waitFor(t, 10*time.Second, func() bool {
		return dnsSrv.queries("retry-after-approval.example") > 0
	}, "the lookup the target gate refused started the cooldown, so the admitted retry was dropped")
}

// The same for a probe: the target gate stops the connection before it is
// opened, and the retry under an approving scope has to reach the transport.
func TestRefusedProbeDoesNotHoldTheCooldown(t *testing.T) {
	e, ct := countingEngine(t)

	e.ProbeSite(context.Background(), 21, "http://refused-target.example/")
	e.ProbeSite(gateOffScope(), 21, "http://refused-target.example/")

	waitFor(t, 10*time.Second, func() bool { return ct.attempts() >= 2 },
		"the probe the target gate refused started the cooldown, so the admitted retry was dropped")
}

// A probe that did reach the network keeps its cooldown: a target that refuses
// the connection is not re-probed on every request.
func TestFailedProbeHoldsTheCooldown(t *testing.T) {
	e, ct := countingEngine(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rawURL := "http://" + ln.Addr().String() + "/"
	_ = ln.Close() // nothing listens there: the probe is attempted and fails

	e.ProbeSite(gateOffScope(), 22, rawURL)
	waitFor(t, 10*time.Second, func() bool { return ct.attempts() == 1 },
		"the first probe never reached the transport")

	e.ProbeSite(gateOffScope(), 22, rawURL)
	time.Sleep(250 * time.Millisecond)
	if n := ct.attempts(); n != 1 {
		t.Fatalf("%d attempts for a target that already failed inside the cooldown window; want 1", n)
	}
}

// A closed engine has no worker left to run a job, so it accepts none: a queued
// job would otherwise be work the caller believes was handed off.
func TestEnqueueAfterCloseIsRefused(t *testing.T) {
	e := &Engine{jobs: make(chan job, 8), closed: make(chan struct{})}
	e.Close()
	e.enqueue(job{kind: jobDNS, id: 41, arg: "closed.example"})
	if n := len(e.jobs); n != 0 {
		t.Fatalf("%d job(s) queued on a closed engine; no worker will run them", n)
	}
}

// A worker that dequeues a job after Close must not start it.
func TestWorkerDoesNotStartAQueuedJobAfterClose(t *testing.T) {
	for i := 0; i < 20; i++ {
		ct := &countingTransport{base: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, context.DeadlineExceeded
		})}
		e := &Engine{
			client: &http.Client{Transport: ct},
			jobs:   make(chan job, 8),
			closed: make(chan struct{}),
		}
		e.enqueue(job{kind: jobHTTP, id: 51, arg: "http://queued-before-close.example/", ctx: context.Background()})
		e.Close()

		done := make(chan struct{})
		go func() {
			e.worker()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("iteration %d: the worker did not stop on a closed engine", i)
		}
		if n := ct.attempts(); n != 0 {
			t.Fatalf("iteration %d: the worker started a queued job after Close", i)
		}
	}
}
