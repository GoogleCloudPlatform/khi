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

// ErrNoValidTokenResolved is returned when no resolver produces a valid token.
var ErrNoValidTokenResolved = errors.New("no valid token returned")

var _ TokenResolver = (*MultiTokenResolver)(nil)

// MultiTokenResolver tries multiple TokenResolvers in order until one succeeds.
type MultiTokenResolver struct {
	resolvers []TokenResolver
}

// NewMultiTokenResolver creates a MultiTokenResolver with the given resolvers.
func NewMultiTokenResolver(resolvers ...TokenResolver) *MultiTokenResolver {
	return &MultiTokenResolver{
		resolvers: resolvers,
	}
}

// Resolve implements TokenResolver.
// It returns early with ctx.Err() if ctx is canceled before starting or after a resolver fails.
func (m *MultiTokenResolver) Resolve(ctx context.Context) (*Token, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resultErrors := []error{
		ErrNoValidTokenResolved,
	}
	for _, resolver := range m.resolvers {
		resolvedToken, err := resolver.Resolve(ctx)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			resultErrors = append(resultErrors, err)
			continue
		}
		return resolvedToken, nil
	}
	return nil, errors.Join(resultErrors...)
}
