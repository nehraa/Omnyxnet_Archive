package p2pnet

import (
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

// ---------------------------------------------------------------------------
// Circuit breaker benchmarks
//
// These benchmarks measure the latency of the most frequently called circuit
// breaker operations under steady-state conditions (i.e. with the breaker
// already warmed up so allocation costs are excluded from the hot path).
// ---------------------------------------------------------------------------

// BenchmarkCircuitBreakerAllowRequest measures the overhead of the hot path:
// checking whether a request is allowed on a *closed* (healthy) circuit breaker.
// This is the most common code path – called before every peer operation.
func BenchmarkCircuitBreakerAllowRequest(b *testing.B) {
	cb := NewPeerCircuitBreaker(DefaultCircuitBreakerConfig(), nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cb.AllowRequest()
	}
}

// BenchmarkCircuitBreakerRecordSuccess measures the cost of recording a
// successful peer operation.  Called after every successful send/receive to
// keep the success counter up-to-date and transition half-open → closed.
func BenchmarkCircuitBreakerRecordSuccess(b *testing.B) {
	cb := NewPeerCircuitBreaker(DefaultCircuitBreakerConfig(), nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cb.RecordSuccess()
	}
}

// BenchmarkCircuitBreakerRecordFailure measures recording failures.  The
// circuit opens after FailureThreshold failures; subsequent iterations
// continue calling RecordFailure on an already-open breaker to benchmark
// that branch as well.
func BenchmarkCircuitBreakerRecordFailure(b *testing.B) {
	cb := NewPeerCircuitBreaker(DefaultCircuitBreakerConfig(), nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cb.RecordFailure()
	}
}

// BenchmarkCircuitBreakerManagerGetOrCreate exercises the manager's per-peer
// breaker lookup / creation path.  The same peer ID is reused so subsequent
// iterations hit the fast map-lookup branch rather than allocating a new breaker.
func BenchmarkCircuitBreakerManagerGetOrCreate(b *testing.B) {
	manager := NewCircuitBreakerManager(nil, nil)
	peerID, _ := peer.Decode("QmBenchPeer1")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		manager.GetOrCreate(peerID)
	}
}

// ---------------------------------------------------------------------------
// Rate limiter benchmarks
//
// The rate limiter is consulted on every inbound connection attempt, so its
// per-call overhead directly affects connection acceptance latency.
// ---------------------------------------------------------------------------

// BenchmarkRateLimiterAllow measures the single-threaded token-bucket check.
// The bucket is pre-created with a large limit (1000 rps) so the benchmark
// measures the Allow logic itself rather than the "rate exceeded" branch.
func BenchmarkRateLimiterAllow(b *testing.B) {
	config := &RateLimiterConfig{
		MaxRequestsPerSecond: 1000,
		MaxBurst:             1000,
		CleanupInterval:      time.Minute,
	}
	rl := NewRateLimiter(config)
	peerID, _ := peer.Decode("QmBenchPeer2")

	// Pre-create the peer bucket so the benchmark measures Allow, not bucket
	// initialisation.  Passing cost=0 does not consume any tokens.
	rl.Allow(peerID, 0)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rl.Allow(peerID, 1)
	}
}

// BenchmarkRateLimiterAllowParallel exercises the rate limiter under concurrent
// load from multiple goroutines sharing a single peer bucket.  The limit is set
// very high so goroutines contend on the mutex rather than the token count.
func BenchmarkRateLimiterAllowParallel(b *testing.B) {
	config := &RateLimiterConfig{
		MaxRequestsPerSecond: 100000,
		MaxBurst:             100000,
		CleanupInterval:      time.Minute,
	}
	rl := NewRateLimiter(config)
	peerID, _ := peer.Decode("QmBenchPeer3")

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			rl.Allow(peerID, 1)
		}
	})
}

// BenchmarkRateLimiterGetRemainingTokens measures the cost of querying the
// current token balance for a peer.  This is used by monitoring/observability
// layers to expose rate-limit headroom without consuming tokens.
func BenchmarkRateLimiterGetRemainingTokens(b *testing.B) {
	rl := NewRateLimiter(nil)
	peerID, _ := peer.Decode("QmBenchPeer4")
	// Pre-create the bucket; cost=0 does not drain any tokens.
	rl.Allow(peerID, 0)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rl.GetRemainingTokens(peerID)
	}
}
