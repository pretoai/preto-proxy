package logging

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func newTestCB(maxFailures uint32, timeout time.Duration) *CircuitBreaker {
	return NewCircuitBreaker(maxFailures, timeout, 0, zap.NewNop())
}

func forceOpen(cb *CircuitBreaker, maxFailures uint32) {
	for i := uint32(0); i < maxFailures; i++ {
		cb.Call(func() error { return errors.New("fail") }) //nolint:errcheck
	}
}

// UT-CB-1: Initial state is Closed
func TestCircuitBreaker_InitialState_Closed(t *testing.T) {
	cb := newTestCB(5, 30*time.Second)
	assert.Equal(t, StateClosed, cb.State())
}

// UT-CB-2: Failures below threshold leave circuit Closed
func TestCircuitBreaker_FailuresBelowThreshold_RemainsClosed(t *testing.T) {
	cb := newTestCB(5, 30*time.Second)

	for i := 0; i < 4; i++ {
		cb.Call(func() error { return errors.New("fail") }) //nolint:errcheck
	}

	assert.Equal(t, StateClosed, cb.State())
}

// UT-CB-3: Reaching maxFailures opens the circuit
func TestCircuitBreaker_FailuresAtThreshold_OpensCircuit(t *testing.T) {
	cb := newTestCB(5, 30*time.Second)
	forceOpen(cb, 5)
	assert.Equal(t, StateOpen, cb.State())
}

// UT-CB-4: Open circuit rejects calls without invoking fn
func TestCircuitBreaker_Open_RejectsCall(t *testing.T) {
	cb := newTestCB(5, 30*time.Second)
	forceOpen(cb, 5)

	called := false
	err := cb.Call(func() error {
		called = true
		return nil
	})

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "circuit breaker is open")
	assert.False(t, called, "fn must not be called when circuit is open")
}

// UT-CB-5: After timeout, Open transitions to HalfOpen on next call
func TestCircuitBreaker_Open_TransitionsToHalfOpen_AfterTimeout(t *testing.T) {
	cb := newTestCB(5, 50*time.Millisecond)
	forceOpen(cb, 5)
	assert.Equal(t, StateOpen, cb.State())

	time.Sleep(100 * time.Millisecond)

	// Next successful call should transition to HalfOpen (then possibly Closed)
	err := cb.Call(func() error { return nil })
	assert.NoError(t, err)
	// After one success in HalfOpen, state should be HalfOpen (needs 3 to close)
	assert.Equal(t, StateHalfOpen, cb.State())
}

// UT-CB-6: HalfOpen with enough successes closes the circuit
func TestCircuitBreaker_HalfOpen_SuccessfulCalls_CloseCircuit(t *testing.T) {
	cb := newTestCB(5, 50*time.Millisecond)
	forceOpen(cb, 5)
	time.Sleep(100 * time.Millisecond)

	// 3 successful calls close the circuit (halfOpenSuccess threshold = 3)
	for i := 0; i < 3; i++ {
		err := cb.Call(func() error { return nil })
		assert.NoError(t, err)
	}

	assert.Equal(t, StateClosed, cb.State())
}

// UT-CB-7: A failure in HalfOpen reopens the circuit
func TestCircuitBreaker_HalfOpen_Failure_ReOpens(t *testing.T) {
	cb := newTestCB(5, 50*time.Millisecond)
	forceOpen(cb, 5)
	time.Sleep(100 * time.Millisecond)

	// Trigger HalfOpen by calling once (success to transition from Open)
	cb.Call(func() error { return nil }) //nolint:errcheck
	assert.Equal(t, StateHalfOpen, cb.State())

	// Now fail in HalfOpen
	cb.Call(func() error { return errors.New("fail") }) //nolint:errcheck
	assert.Equal(t, StateOpen, cb.State())
}

// UT-CB-8: Production config uses 30-second timeout
func TestCircuitBreaker_30SecondTimeout_ProductionConfig(t *testing.T) {
	cb := NewCircuitBreaker(5, 30*time.Second, 0, zap.NewNop())
	assert.Equal(t, 30*time.Second, cb.timeout)
}
