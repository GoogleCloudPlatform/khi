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

package token

import (
	"context"
	"errors"
)

var (
	_ TokenResolver = (*SpyTokenResolver)(nil)
	_ TokenResolver = (*MockErrorTokenResolver)(nil)
)

// SpyTokenResolver is a mock TokenResolver that returns predefined tokens in sequence.
type SpyTokenResolver struct {
	tokenResponse []*Token
	callCount     int
}

// MockErrorTokenResolver is a mock TokenResolver that always returns an error.
type MockErrorTokenResolver struct{}

// NewSpyTokenResolver creates a SpyTokenResolver that returns the given tokenResponse sequence.
func NewSpyTokenResolver(tokenResponse ...*Token) *SpyTokenResolver {
	return &SpyTokenResolver{
		tokenResponse: tokenResponse,
	}
}

// Resolve implements TokenResolver.
func (m *SpyTokenResolver) Resolve(ctx context.Context) (*Token, error) {
	if m.callCount < len(m.tokenResponse) {
		m.callCount++
		return m.tokenResponse[m.callCount-1], nil
	}
	return nil, errors.New("no expected token response supplied")
}

// NewMockErrorTokenResolver creates a MockErrorTokenResolver.
func NewMockErrorTokenResolver() *MockErrorTokenResolver {
	return &MockErrorTokenResolver{}
}

// Resolve implements TokenResolver.
func (m *MockErrorTokenResolver) Resolve(ctx context.Context) (*Token, error) {
	return nil, errors.New("test error")
}
