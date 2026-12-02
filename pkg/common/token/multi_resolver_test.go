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
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestMultiTokenResolver_Resolve verifies ordered resolver fallback, error aggregation, and empty resolver handling.
func TestMultiTokenResolver_Resolve(t *testing.T) {
	firstErr := errors.New("first resolver failed")
	secondErr := errors.New("second resolver failed")
	testCases := []struct {
		name      string
		resolvers []TokenResolver
		want      *Token
		wantErrs  []error
	}{
		// Returns ErrNoValidTokenResolved when no resolvers are configured.
		{
			name:      "without any resolvers",
			resolvers: make([]TokenResolver, 0),
			wantErrs:  []error{ErrNoValidTokenResolved},
		},
		// Returns the token from the first succeeding resolver.
		{
			name: "with the first successful resolver",
			resolvers: []TokenResolver{
				NewSpyTokenResolver(New("foo")),
			},
			want: New("foo"),
		},
		// Skips a failing resolver and returns the token from the subsequent resolver.
		{
			name: "with the erroneous resolver and successful resolver",
			resolvers: []TokenResolver{
				NewMockErrorTokenResolver(),
				NewSpyTokenResolver(New("foo")),
			},
			want: New("foo"),
		},
		// Joins ErrNoValidTokenResolved with every resolver error when all resolvers fail.
		{
			name: "when all resolvers fail",
			resolvers: []TokenResolver{
				&funcTokenResolver{resolve: func(context.Context) (*Token, error) { return nil, firstErr }},
				&funcTokenResolver{resolve: func(context.Context) (*Token, error) { return nil, secondErr }},
			},
			wantErrs: []error{ErrNoValidTokenResolved, firstErr, secondErr},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resolver := NewMultiTokenResolver(tc.resolvers...)

			got, err := resolver.Resolve(context.Background())

			if len(tc.wantErrs) > 0 {
				assertWrappedErrors(t, err, tc.wantErrs)
				return
			}
			if err != nil {
				t.Fatalf("Resolve() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Resolve() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMultiTokenResolver_ResolveContextCanceled verifies that Resolve returns ctx.Err() without invoking any resolver when ctx is pre-canceled.
func TestMultiTokenResolver_ResolveContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	firstCalls, secondCalls := 0, 0
	resolver := NewMultiTokenResolver(
		&funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				firstCalls++
				return nil, errors.New("first failed")
			},
		},
		&funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				secondCalls++
				return New("unused"), nil
			},
		},
	)

	got, err := resolver.Resolve(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Resolve() error = %v, want context.Canceled", err)
	}
	if got != nil {
		t.Errorf("Resolve() token = %v, want nil", got)
	}
	if firstCalls != 0 {
		t.Errorf("first resolver calls = %d, want 0", firstCalls)
	}
	if secondCalls != 0 {
		t.Errorf("second resolver calls = %d, want 0", secondCalls)
	}
}

// TestMultiTokenResolver_ResolveCanceledAfterFirstFailure verifies that Resolve stops without invoking subsequent resolvers when ctx becomes canceled after a failure.
func TestMultiTokenResolver_ResolveCanceledAfterFirstFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstCalls, secondCalls := 0, 0
	resolver := NewMultiTokenResolver(
		&funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				firstCalls++
				cancel()
				return nil, errors.New("first failed")
			},
		},
		&funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				secondCalls++
				return New("unused"), nil
			},
		},
	)

	got, err := resolver.Resolve(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Resolve() error = %v, want context.Canceled", err)
	}
	if got != nil {
		t.Errorf("Resolve() token = %v, want nil", got)
	}
	if firstCalls != 1 {
		t.Errorf("first resolver calls = %d, want 1", firstCalls)
	}
	if secondCalls != 0 {
		t.Errorf("second resolver calls = %d, want 0", secondCalls)
	}
}

func assertWrappedErrors(t *testing.T, err error, wantErrs []error) {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil error, want errors %v", wantErrs)
	}
	for _, wantErr := range wantErrs {
		if !errors.Is(err, wantErr) {
			t.Errorf("error = %v, want %v", err, wantErr)
		}
	}
}
