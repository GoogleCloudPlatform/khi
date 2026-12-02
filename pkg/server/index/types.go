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

package index

import (
	"slices"
	"sync"
)

var (
	indexTagGeneratorsMu sync.RWMutex
	indexTagGenerators   []IndexTagGenerator
)

// IndexTagGenerator generates a list of HTML tags to be injected into index.html.
type IndexTagGenerator interface {
	// GenerateTags returns the HTML tags to inject into the document header.
	GenerateTags() []string
}

// AddTagGenerator registers an IndexTagGenerator to include its tags in index.html.
// It panics if generator is nil.
func AddTagGenerator(generator IndexTagGenerator) {
	if generator == nil {
		panic("index: tag generator must not be nil")
	}
	indexTagGeneratorsMu.Lock()
	defer indexTagGeneratorsMu.Unlock()
	indexTagGenerators = append(indexTagGenerators, generator)
}

// GenerateTags collects and returns all HTML header tags produced by registered tag generators in registration order.
func GenerateTags() []string {
	indexTagGeneratorsMu.RLock()
	generators := slices.Clone(indexTagGenerators)
	indexTagGeneratorsMu.RUnlock()

	result := make([]string, 0, len(generators))
	for _, generator := range generators {
		result = append(result, generator.GenerateTags()...)
	}
	return result
}
