// Copyright 2024 Google LLC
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

// Package worker provides bounded goroutine pools and parallel chunk processing utilities.
package worker

import (
	"sync"

	"github.com/GoogleCloudPlatform/khi/pkg/common/errorreport"
)

// Pool executes functions concurrently in goroutines up to a configured concurrency limit.
type Pool struct {
	semaphore chan struct{}
	waitGroup *sync.WaitGroup
}

// NewPool creates a Pool allowing up to maxParallelCount concurrent goroutines, clamping values below 1 to 1.
func NewPool(maxParallelCount int) *Pool {
	if maxParallelCount < 1 {
		maxParallelCount = 1
	}
	return &Pool{
		semaphore: make(chan struct{}, maxParallelCount),
		waitGroup: &sync.WaitGroup{},
	}
}

// Run schedules f to execute in the pool, blocking if maxParallelCount goroutines are already running.
//
// The pool slot and WaitGroup counter are released before errorreport.CheckAndReportPanic reports and re-panics.
func (p *Pool) Run(f func()) {
	p.waitGroup.Add(1)
	p.semaphore <- struct{}{}
	go func() {
		defer errorreport.CheckAndReportPanic()
		defer func() {
			<-p.semaphore
			p.waitGroup.Done()
		}()
		f()
	}()
}

// Wait blocks until all goroutines started via Run have completed.
func (p *Pool) Wait() {
	p.waitGroup.Wait()
}
