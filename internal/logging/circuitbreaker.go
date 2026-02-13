package logging

import (
	"errors"
	"sync"
	"time"

	"go.uber.org/zap"
)

// CircuitState represents the state of the circuit breaker
type CircuitState int

const (
	StateClosed CircuitState = iota  // Normal operation
	StateOpen                         // Failing - reject calls
	StateHalfOpen                     // Testing if service recovered
)

// Gap #11: Circuit breaker for ClickHouse writes
type CircuitBreaker struct {
	maxFailures     uint32
	timeout         time.Duration
	interval        time.Duration

	state           CircuitState
	failures        uint32
	lastFailTime    time.Time
	halfOpenSuccess uint32

	mu              sync.RWMutex
	logger          *zap.Logger
}

// NewCircuitBreaker creates a new circuit breaker
func NewCircuitBreaker(maxFailures uint32, timeout time.Duration, interval time.Duration, logger *zap.Logger) *CircuitBreaker {
	return &CircuitBreaker{
		maxFailures: maxFailures,
		timeout:     timeout,
		interval:    interval,
		state:       StateClosed,
		logger:      logger,
	}
}

// Call executes a function through the circuit breaker
func (cb *CircuitBreaker) Call(fn func() error) error {
	cb.mu.Lock()

	// Check if we should transition from Open to HalfOpen
	if cb.state == StateOpen && time.Since(cb.lastFailTime) > cb.timeout {
		cb.state = StateHalfOpen
		cb.halfOpenSuccess = 0
		cb.logger.Info("circuit breaker transitioning to half-open")
	}

	state := cb.state
	cb.mu.Unlock()

	// Reject calls if circuit is open
	if state == StateOpen {
		return errors.New("circuit breaker is open")
	}

	// Execute the function
	err := fn()

	cb.mu.Lock()
	defer cb.mu.Unlock()

	if err != nil {
		cb.recordFailure()
		return err
	}

	cb.recordSuccess()
	return nil
}

func (cb *CircuitBreaker) recordFailure() {
	cb.failures++
	cb.lastFailTime = time.Now()

	switch cb.state {
	case StateClosed:
		if cb.failures >= cb.maxFailures {
			cb.state = StateOpen
			cb.logger.Error("circuit breaker opened",
				zap.Uint32("failures", cb.failures),
			)
		}

	case StateHalfOpen:
		cb.state = StateOpen
		cb.logger.Warn("circuit breaker reopened after half-open failure")
	}
}

func (cb *CircuitBreaker) recordSuccess() {
	switch cb.state {
	case StateClosed:
		cb.failures = 0

	case StateHalfOpen:
		cb.halfOpenSuccess++
		if cb.halfOpenSuccess >= 3 {
			cb.state = StateClosed
			cb.failures = 0
			cb.logger.Info("circuit breaker closed after successful recovery")
		}
	}
}

// State returns the current state
func (cb *CircuitBreaker) State() CircuitState {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.state
}

// Reset resets the circuit breaker to closed state
func (cb *CircuitBreaker) Reset() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.state = StateClosed
	cb.failures = 0
	cb.halfOpenSuccess = 0
	cb.logger.Info("circuit breaker manually reset")
}
