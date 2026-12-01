// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package ttlcleaner

import (
	"log/slog"
	"sync"
	"time"
)

// ExpirableTarget defines the interface for resource pools whose entries have TTLs and can be evicted.
type ExpirableTarget[K comparable] interface {
	// Expirations returns a snapshot mapping active keys to their expiration timestamps.
	Expirations() map[K]time.Time

	// Evict removes and cleans up the resource associated with the given key.
	Evict(key K) error
}

// TTLCleaner periodically sweeps an ExpirableTarget and evicts entries whose expiration timestamp has passed.
type TTLCleaner[K comparable] struct {
	target   ExpirableTarget[K]
	interval time.Duration
	mu       sync.Mutex
	stopChan chan struct{}
	doneChan chan struct{}
}

// NewTTLCleaner creates a new TTLCleaner instance for the given target and sweep interval.
func NewTTLCleaner[K comparable](target ExpirableTarget[K], interval time.Duration) *TTLCleaner[K] {
	return &TTLCleaner[K]{
		target:   target,
		interval: interval,
	}
}

// Start launches the background goroutine that periodically performs cleanup.
// Calling Start when already running is a no-op, calling Start after Stop restarts cleanup, and a non-positive interval panics synchronously.
func (c *TTLCleaner[K]) Start() {
	for {
		prevDone := c.tryStart()
		if prevDone == nil {
			return
		}
		<-prevDone
	}
}

// Stop stops the background cleanup goroutine and waits for it to exit.
// Calling Stop before Start or concurrently from multiple callers is safe, and all callers wait until any in-flight sweep exits.
func (c *TTLCleaner[K]) Stop() {
	c.mu.Lock()
	if c.stopChan != nil {
		close(c.stopChan)
		c.stopChan = nil
	}
	doneChan := c.doneChan
	c.mu.Unlock()

	if doneChan != nil {
		<-doneChan
	}
}

// Sweep checks all active entries in the target, evicts those expired before now, and returns evicted keys.
func (c *TTLCleaner[K]) Sweep(now time.Time) []K {
	expirations := c.target.Expirations()
	var evictedKeys []K
	for key, expiresAt := range expirations {
		if now.After(expiresAt) {
			if err := c.target.Evict(key); err != nil {
				slog.Warn("Failed to evict expired entry in TTLCleaner", "error", err)
				continue
			}
			evictedKeys = append(evictedKeys, key)
		}
	}
	return evictedKeys
}

func (c *TTLCleaner[K]) tryStart() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.stopChan != nil {
		return nil
	}
	if c.doneChan != nil {
		select {
		case <-c.doneChan:
		default:
			return c.doneChan
		}
	}

	// Construct the ticker before mutating state so a non-positive interval panics synchronously without leaving the cleaner partially started.
	ticker := time.NewTicker(c.interval)
	stopChan := make(chan struct{})
	doneChan := make(chan struct{})
	c.stopChan = stopChan
	c.doneChan = doneChan

	go c.run(ticker, stopChan, doneChan)
	return nil
}

func (c *TTLCleaner[K]) run(ticker *time.Ticker, stopChan <-chan struct{}, doneChan chan<- struct{}) {
	// Close doneChan after ticker.Stop runs so waiting Start or Stop callers never observe an active ticker after return.
	defer close(doneChan)
	defer ticker.Stop()

	for {
		select {
		case <-stopChan:
			return
		default:
		}

		select {
		case <-stopChan:
			return
		case now := <-ticker.C:
			c.Sweep(now)
		}
	}
}
