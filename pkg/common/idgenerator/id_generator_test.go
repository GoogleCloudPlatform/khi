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

package idgenerator

import (
	"sync"
)

// collectConcurrentIDs invokes generator.Generate concurrently across goroutines and returns the unique IDs and any duplicates.
func collectConcurrentIDs(generator IDGenerator, numGoroutines, idsPerGoroutine int) (map[string]struct{}, []string) {
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	ready.Add(numGoroutines)
	wg.Add(numGoroutines)

	start := make(chan struct{})
	generatedIDs := make(map[string]struct{}, numGoroutines*idsPerGoroutine)
	var duplicates []string
	var mu sync.Mutex

	for range numGoroutines {
		go func() {
			defer wg.Done()
			ready.Done()
			<-start
			for range idsPerGoroutine {
				id := generator.Generate()
				mu.Lock()
				if _, exists := generatedIDs[id]; exists {
					duplicates = append(duplicates, id)
				}
				generatedIDs[id] = struct{}{}
				mu.Unlock()
			}
		}()
	}

	ready.Wait()
	close(start)
	wg.Wait()

	return generatedIDs, duplicates
}
