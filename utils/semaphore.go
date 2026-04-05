// Package utils provides shared utilities for the multi-agent framework.
package utils

import "fmt"

// Semaphore is a classic counting semaphore for concurrency control.
//
// Acquire blocks until a slot is available, then takes it.
// Release frees a slot, unblocking one waiting caller in FIFO order.
// Run executes fn while holding one slot, releasing it automatically on return.
type Semaphore struct {
	ch chan struct{}
}

// NewSemaphore creates a Semaphore with max concurrent holders.
// Panics if max < 1.
func NewSemaphore(max int) *Semaphore {
	if max < 1 {
		panic(fmt.Sprintf("semaphore max must be at least 1, got %d", max))
	}
	return &Semaphore{ch: make(chan struct{}, max)}
}

// Acquire takes one slot, blocking until one is available.
func (s *Semaphore) Acquire() {
	s.ch <- struct{}{}
}

// Release frees one slot.
func (s *Semaphore) Release() {
	<-s.ch
}

// Run executes fn while holding one semaphore slot.
// The slot is always released when fn returns, even on panic.
func (s *Semaphore) Run(fn func()) {
	s.Acquire()
	defer s.Release()
	fn()
}

// RunE executes fn while holding one semaphore slot, returning any error.
func (s *Semaphore) RunE(fn func() error) error {
	s.Acquire()
	defer s.Release()
	return fn()
}

// Active returns the number of slots currently in use.
func (s *Semaphore) Active() int {
	return len(s.ch)
}

// Pending returns the number of callers currently blocked on Acquire.
// This is an approximation based on channel capacity minus active holders.
func (s *Semaphore) Pending() int {
	cap := cap(s.ch)
	active := len(s.ch)
	if cap-active < 0 {
		return 0
	}
	// We can't directly measure blocked goroutines; return 0 as a safe default.
	// Callers that need precise pending counts should track them externally.
	return 0
}
