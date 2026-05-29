package p2pnet

import (
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/logging"

	"github.com/libp2p/go-libp2p/core/peer"
)

// CircuitBreaker states
type CircuitState int

const (
	CircuitClosed CircuitState = iota // Normal operation
	CircuitHalfOpen                    // Testing if connection is healthy
	CircuitOpen                        // Failing, rejecting requests
)

// CircuitBreakerConfig holds circuit breaker configuration
type CircuitBreakerConfig struct {
	FailureThreshold  int           // Number of failures before opening circuit
	SuccessThreshold  int           // Number of successes needed to close circuit
	Timeout           time.Duration // How long circuit stays open
	HalfOpenMaxCalls int           // Max concurrent calls in half-open state
}

// DefaultCircuitBreakerConfig returns sensible defaults
func DefaultCircuitBreakerConfig() *CircuitBreakerConfig {
	return &CircuitBreakerConfig{
		FailureThreshold:  5,
		SuccessThreshold:  3,
		Timeout:           30 * time.Second,
		HalfOpenMaxCalls:  3,
	}
}

// PeerCircuitBreaker manages circuit breaker state for a single peer
type PeerCircuitBreaker struct {
	mu            sync.RWMutex
	state         CircuitState
	failures      int
	successes     int
	lastFailure   time.Time
	halfOpenCalls int
	config        *CircuitBreakerConfig
	logger        *logging.Logger
}

// NewPeerCircuitBreaker creates a new circuit breaker for a peer
func NewPeerCircuitBreaker(config *CircuitBreakerConfig, logger *logging.Logger) *PeerCircuitBreaker {
	if config == nil {
		config = DefaultCircuitBreakerConfig()
	}
	if logger == nil {
		logger = logging.NewLogger(logging.LevelWarn)
	}
	return &PeerCircuitBreaker{
		state:  CircuitClosed,
		config: config,
		logger: logger,
	}
}

// RecordSuccess records a successful operation
func (cb *PeerCircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case CircuitClosed:
		cb.failures = 0
		cb.successes++
	case CircuitHalfOpen:
		cb.successes++
		cb.halfOpenCalls--
		if cb.successes >= cb.config.SuccessThreshold {
			cb.state = CircuitClosed
			cb.successes = 0
			cb.logger.Info("Circuit breaker closed", "failures", cb.failures)
		}
	}
}

// RecordFailure records a failed operation
func (cb *PeerCircuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.lastFailure = time.Now()
	cb.failures++
	cb.successes = 0

	switch cb.state {
	case CircuitClosed:
		if cb.failures >= cb.config.FailureThreshold {
			cb.state = CircuitOpen
			if cb.logger != nil {
				cb.logger.Warn("Circuit breaker opened", "failures", cb.failures, "threshold", cb.config.FailureThreshold)
			}
		}
	case CircuitHalfOpen:
		cb.state = CircuitOpen
		cb.halfOpenCalls = 0
		if cb.logger != nil {
			cb.logger.Warn("Circuit breaker reopened after half-open failure")
		}
	}
}

// AllowRequest checks if a request should be allowed
func (cb *PeerCircuitBreaker) AllowRequest() bool {
	cb.mu.RLock()
	defer cb.mu.RUnlock()

	switch cb.state {
	case CircuitClosed:
		return true
	case CircuitOpen:
		// Check if timeout has passed to transition to half-open
		if time.Since(cb.lastFailure) > cb.config.Timeout {
			return false // Will transition to half-open
		}
		return false
	case CircuitHalfOpen:
		if cb.halfOpenCalls < cb.config.HalfOpenMaxCalls {
			cb.halfOpenCalls++
			return true
		}
		return false
	}
	return false
}

// GetState returns the current circuit state
func (cb *PeerCircuitBreaker) GetState() CircuitState {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.state
}

// TryHalfOpen attempts to transition from open to half-open state
func (cb *PeerCircuitBreaker) TryHalfOpen() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state == CircuitOpen && time.Since(cb.lastFailure) > cb.config.Timeout {
		cb.state = CircuitHalfOpen
		cb.successes = 0
		cb.halfOpenCalls = 0
		cb.logger.Info("Circuit breaker transitioning to half-open")
		return true
	}
	return false
}

// CircuitBreakerManager manages circuit breakers for all peers
type CircuitBreakerManager struct {
	mu           sync.RWMutex
	breakers     map[peer.ID]*PeerCircuitBreaker
	config       *CircuitBreakerConfig
	logger       *logging.Logger
	defaultConf  *CircuitBreakerConfig
}

// NewCircuitBreakerManager creates a new manager for peer circuit breakers
func NewCircuitBreakerManager(config *CircuitBreakerConfig, logger *logging.Logger) *CircuitBreakerManager {
	if config == nil {
		config = DefaultCircuitBreakerConfig()
	}
	return &CircuitBreakerManager{
		breakers:    make(map[peer.ID]*PeerCircuitBreaker),
		config:      config,
		logger:      logger,
		defaultConf: config,
	}
}

// GetOrCreate gets or creates a circuit breaker for a peer
func (m *CircuitBreakerManager) GetOrCreate(peerID peer.ID) *PeerCircuitBreaker {
	m.mu.Lock()
	defer m.mu.Unlock()

	if cb, exists := m.breakers[peerID]; exists {
		return cb
	}

	cb := NewPeerCircuitBreaker(m.defaultConf, m.logger)
	m.breakers[peerID] = cb
	return cb
}

// Remove removes a circuit breaker for a peer
func (m *CircuitBreakerManager) Remove(peerID peer.ID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.breakers, peerID)
}

// GetState returns the state of a peer's circuit breaker
func (m *CircuitBreakerManager) GetState(peerID peer.ID) CircuitState {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if cb, exists := m.breakers[peerID]; exists {
		return cb.GetState()
	}
	return CircuitClosed
}

// CleanupOld removes circuit breakers for peers not in the active set
func (m *CircuitBreakerManager) CleanupOld(activePeers map[peer.ID]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for peerID := range m.breakers {
		if !activePeers[peerID] {
			delete(m.breakers, peerID)
		}
	}
}

// PeriodicCheck runs periodic circuit breaker maintenance
func (m *CircuitBreakerManager) PeriodicCheck() {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for peerID, cb := range m.breakers {
		if cb.GetState() == CircuitOpen {
			if cb.TryHalfOpen() {
				m.logger.Info("Circuit breaker attempting recovery", "peer", peerID)
			}
		}
	}
}
