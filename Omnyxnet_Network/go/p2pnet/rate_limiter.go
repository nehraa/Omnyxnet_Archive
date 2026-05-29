package p2pnet

import (
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/logging"

	"github.com/libp2p/go-libp2p/core/peer"
)

// RateLimiterConfig holds rate limiter configuration
type RateLimiterConfig struct {
	MaxRequestsPerSecond int           // Maximum requests per second per peer
	MaxBurst            int           // Maximum burst size
	CleanupInterval     time.Duration // How often to clean up stale entries
}

// DefaultRateLimiterConfig returns sensible defaults
func DefaultRateLimiterConfig() *RateLimiterConfig {
	return &RateLimiterConfig{
		MaxRequestsPerSecond: 100,
		MaxBurst:            200,
		CleanupInterval:     time.Minute,
	}
}

// RateLimiter implements token bucket rate limiting per peer
type RateLimiter struct {
	mu           sync.RWMutex
	peerLimits   map[peer.ID]*tokenBucket
	config       *RateLimiterConfig
	logger       *logging.Logger
}

// tokenBucket implements token bucket algorithm
type tokenBucket struct {
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time
}

// newTokenBucket creates a new token bucket
func newTokenBucket(maxTokens int, refillRate float64) *tokenBucket {
	return &tokenBucket{
		tokens:     float64(maxTokens),
		maxTokens:  float64(maxTokens),
		refillRate: refillRate,
		lastRefill: time.Now(),
	}
}

// refill adds tokens based on time elapsed
func (tb *tokenBucket) refill() {
	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	tb.tokens += elapsed * tb.refillRate
	if tb.tokens > tb.maxTokens {
		tb.tokens = tb.maxTokens
	}
	tb.lastRefill = now
}

// consume tries to consume n tokens, returns true if successful
func (tb *tokenBucket) consume(n int) bool {
	tb.refill()
	if tb.tokens >= float64(n) {
		tb.tokens -= float64(n)
		return true
	}
	return false
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter(config *RateLimiterConfig) *RateLimiter {
	if config == nil {
		config = DefaultRateLimiterConfig()
	}
	// Ensure cleanup interval is positive
	if config.CleanupInterval <= 0 {
		config.CleanupInterval = time.Minute
	}

	rl := &RateLimiter{
		peerLimits: make(map[peer.ID]*tokenBucket),
		config:     config,
		logger:    logging.NewLogger(logging.LevelInfo),
	}

	// Start cleanup goroutine
	go rl.cleanupLoop()

	return rl
}

// Allow checks if a request from a peer is allowed
func (rl *RateLimiter) Allow(peerID peer.ID, tokens int) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	bucket, exists := rl.peerLimits[peerID]
	if !exists {
		bucket = newTokenBucket(rl.config.MaxBurst, float64(rl.config.MaxRequestsPerSecond))
		rl.peerLimits[peerID] = bucket
	}

	allowed := bucket.consume(tokens)
	if !allowed {
		rl.logger.Warn("Rate limit exceeded", "peer", peerID, "tokens", tokens)
	}
	return allowed
}

// AllowWithCost checks if a request is allowed with custom cost
func (rl *RateLimiter) AllowWithCost(peerID peer.ID, cost float64) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	bucket, exists := rl.peerLimits[peerID]
	if !exists {
		bucket = newTokenBucket(rl.config.MaxBurst, float64(rl.config.MaxRequestsPerSecond))
		rl.peerLimits[peerID] = bucket
	}

	// Convert cost to integer tokens (minimum 1)
	tokens := int(cost)
	if tokens < 1 {
		tokens = 1
	}

	allowed := bucket.consume(tokens)
	if !allowed {
		rl.logger.Warn("Rate limit exceeded", "peer", peerID, "cost", cost)
	}
	return allowed
}

// Reset resets the rate limit for a peer
func (rl *RateLimiter) Reset(peerID peer.ID) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	delete(rl.peerLimits, peerID)
}

// GetRemainingTokens returns the remaining tokens for a peer
func (rl *RateLimiter) GetRemainingTokens(peerID peer.ID) float64 {
	rl.mu.RLock()
	defer rl.mu.RUnlock()

	if bucket, exists := rl.peerLimits[peerID]; exists {
		bucket.refill()
		return bucket.tokens
	}
	return float64(rl.config.MaxBurst)
}

// cleanupLoop periodically removes stale peer entries
func (rl *RateLimiter) cleanupLoop() {
	ticker := time.NewTicker(rl.config.CleanupInterval)
	defer ticker.Stop()

	for range ticker.C {
		rl.cleanup()
	}
}

// cleanup removes stale peer entries
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	for peerID, bucket := range rl.peerLimits {
		bucket.refill()
		// Remove peers with no tokens for more than 5 minutes
		if bucket.tokens < 1 && now.Sub(bucket.lastRefill) > 5*time.Minute {
			delete(rl.peerLimits, peerID)
		}
	}
}

// SetConfig updates the rate limiter configuration
func (rl *RateLimiter) SetConfig(config *RateLimiterConfig) {
	if config != nil {
		rl.config = config
	}
}

// Close stops the rate limiter
func (rl *RateLimiter) Close() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.peerLimits = make(map[peer.ID]*tokenBucket)
}

// GlobalRateLimiter provides a global rate limiter instance
var globalRateLimiter = NewRateLimiter(nil)

// AllowGlobal checks if a request from a peer is allowed using global rate limiter
func AllowGlobal(peerID peer.ID, tokens int) bool {
	return globalRateLimiter.Allow(peerID, tokens)
}

// ResetGlobal resets the global rate limit for a peer
func ResetGlobal(peerID peer.ID) {
	globalRateLimiter.Reset(peerID)
}
