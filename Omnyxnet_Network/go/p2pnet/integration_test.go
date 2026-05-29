package p2pnet

import (
	"context"
	"testing"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/logging"

	"github.com/libp2p/go-libp2p/core/peer"
)

// TestCircuitBreakerOpen tests circuit breaker opening
func TestCircuitBreakerOpen(t *testing.T) {
	config := &CircuitBreakerConfig{
		FailureThreshold: 3,
		SuccessThreshold: 2,
		Timeout:         50 * time.Millisecond,
		HalfOpenMaxCalls: 1,
	}
	cb := NewPeerCircuitBreaker(config, nil)

	// Initially should allow requests
	if !cb.AllowRequest() {
		t.Error("Expected circuit breaker to allow initial request")
	}

	// Record failures to open circuit
	cb.RecordFailure()
	cb.RecordFailure()
	cb.RecordFailure()

	// Should now block requests
	if cb.AllowRequest() {
		t.Error("Expected circuit breaker to block requests when open")
	}

	// Check state
	if cb.GetState() != CircuitOpen {
		t.Errorf("Expected open state, got %v", cb.GetState())
	}
}

// TestCircuitBreakerManager tests manager
func TestCircuitBreakerManager(t *testing.T) {
	manager := NewCircuitBreakerManager(nil, nil)
	testPeerID, _ := peer.Decode("QmTestPeer456")

	state := manager.GetState(testPeerID)
	if state != CircuitClosed {
		t.Errorf("Expected closed state, got %v", state)
	}
}

// TestRateLimiterBasic tests basic rate limiting
func TestRateLimiterBasic(t *testing.T) {
	testPeerID, _ := peer.Decode("QmTestPeer789")
	config := &RateLimiterConfig{
		MaxRequestsPerSecond: 10,
		MaxBurst:            5,
		CleanupInterval:     time.Minute,
	}

	rl := NewRateLimiter(config)

	// Initial burst should be allowed
	for i := 0; i < 5; i++ {
		if !rl.Allow(testPeerID, 1) {
			t.Errorf("Expected request %d to be allowed", i)
		}
	}

	// Next request should be rate limited
	if rl.Allow(testPeerID, 1) {
		t.Error("Expected rate limit to block excess request")
	}
}

// TestCorrelationID tests correlation ID generation
func TestCorrelationID(t *testing.T) {
	id1 := logging.GenerateCorrelationID()
	id2 := logging.GenerateCorrelationID()

	if id1 == "" {
		t.Error("Expected non-empty correlation ID")
	}

	if id1 == id2 {
		t.Error("Expected unique correlation IDs")
	}

	// Test context propagation
	ctx := context.Background()
	ctx = logging.ContextWithCorrelationID(ctx, id1)

	if logging.GetCorrelationIDFromContext(ctx) != id1 {
		t.Errorf("Expected correlation ID %s in context", id1)
	}
}

// TestLoggerWithCorrelation tests logger with correlation ID
func TestLoggerWithCorrelation(t *testing.T) {
	logger := logging.NewLogger(logging.LevelInfo)
	peerIDStr := "QmTestPeerLogger"

	loggerWithID := logger.WithCorrelationID(peerIDStr)

	if loggerWithID.GetCorrelationID() != peerIDStr {
		t.Errorf("Expected correlation ID %s, got %s", peerIDStr, loggerWithID.GetCorrelationID())
	}
}
