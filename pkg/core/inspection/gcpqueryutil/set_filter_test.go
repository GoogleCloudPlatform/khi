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

package gcpqueryutil

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestParseSetFilter verifies parsing, alias expansion, subtraction, lowercase conversion, and validation errors for set filters.
func TestParseSetFilter(t *testing.T) {
	var testAliasMap SetFilterAliasToItemsMap = map[string][]string{
		"foobar": {"foo", "bar"},
	}
	testCases := []struct {
		Filter         string
		AllowAny       bool
		AllowSubtract  bool
		ToLowerCase    bool
		ExpectedResult *SetFilterParseResult
	}{
		{
			Filter:        "",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        " ",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        " - ",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "Unexpected filter element `-`. Expecting item or alias after `-`.",
			},
		},
		{
			Filter:        " -@any ",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "Unsupported filter element `-@any`",
			},
		},
		{
			Filter:        "foo",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives: []string{
					"foo",
				},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        "Foo",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives: []string{
					"Foo",
				},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        " foo ",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives: []string{
					"foo",
				},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			// qux is not included in the set. It should be ignored.
			Filter:        "foo bar -qux",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{"bar", "foo"},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        "foo bar -foo",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{"bar"},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        "@foobar -foo",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{"bar"},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		{
			Filter:        "@invalidalias -foo",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "alias `invalidalias` was not found",
			},
		},
		{
			Filter:        "must,be,splitted,by,space",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "filter value must be whitespace split series of [a-zA-Z0-9\\-_]+",
			},
		},
		{
			Filter:        "@any -foo",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{"foo"},
				ValidationError: "",
				SubtractMode:    true,
			},
		},
		{
			Filter:        "@any -@foobar bar",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{"foo"},
				ValidationError: "",
				SubtractMode:    true,
			},
		},
		{
			Filter:        "@foobar bar Quux",
			AllowAny:      true,
			AllowSubtract: true,
			ToLowerCase:   true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{"quux", "bar", "foo"},
				Subtractives:    []string{},
				ValidationError: "",
			},
		},
		{
			Filter:        "@any bar -Foo",
			AllowAny:      true,
			AllowSubtract: true,
			ToLowerCase:   true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{"foo"},
				ValidationError: "",
				SubtractMode:    true,
			},
		},
		{
			Filter:        "-foo",
			AllowAny:      false,
			AllowSubtract: false,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "Subtract filter is not supported in this filter",
				SubtractMode:    false,
			},
		},
		// Rejects @any as an unknown alias when allowAny is false.
		{
			Filter:        "@any",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "alias `any` was not found",
			},
		},
		// Enables subtract mode with empty additives and subtractives when @any is given alone.
		{
			Filter:        "@any",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    true,
			},
		},
		// Reports Pass 1 invalid character syntax error before Pass 2 -@any evaluation.
		{
			Filter:        "-@any invalid$$$",
			AllowAny:      true,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "filter value must be whitespace split series of [a-zA-Z0-9\\-_]+",
			},
		},
		// Cancels all additives when every included item is also subtracted.
		{
			Filter:        "foo -foo",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
		// Rejects tab-separated tokens because splitting occurs only on spaces and tabs fail element regex validation.
		{
			Filter:        "foo\tbar",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				ValidationError: "filter value must be whitespace split series of [a-zA-Z0-9\\-_]+",
			},
		},
		// Trims leading and trailing non-space whitespace from space-split tokens while skipping whitespace-only tokens.
		{
			Filter:        "\t\n \tfoo\r",
			AllowAny:      false,
			AllowSubtract: true,
			ExpectedResult: &SetFilterParseResult{
				Additives:       []string{"foo"},
				Subtractives:    []string{},
				ValidationError: "",
				SubtractMode:    false,
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(fmt.Sprintf("testcase %s", testCase.Filter), func(t *testing.T) {
			result, err := ParseSetFilter(testCase.Filter, testAliasMap, testCase.AllowAny, testCase.AllowSubtract, testCase.ToLowerCase)

			if err != nil {
				t.Fatalf("ParseSetFilter() unexpected error: %v", err)
			}
			if diff := cmp.Diff(testCase.ExpectedResult, result); diff != "" {
				t.Errorf("ParseSetFilter() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestParseSetFilterNilAliases verifies parsing behavior with nil aliases for plain items, @any, and alias lookups.
func TestParseSetFilterNilAliases(t *testing.T) {
	testCases := []struct {
		name     string
		filter   string
		allowAny bool
		want     *SetFilterParseResult
	}{
		// Parses plain additive and subtractive items without requiring a non-nil alias map.
		{
			name:     "plain items",
			filter:   "foo -bar",
			allowAny: false,
			want: &SetFilterParseResult{
				Additives:    []string{"foo"},
				Subtractives: []string{},
			},
		},
		// Enables subtract mode for @any even when aliases is nil.
		{
			name:     "any mode",
			filter:   "@any -foo",
			allowAny: true,
			want: &SetFilterParseResult{
				Additives:    []string{},
				Subtractives: []string{"foo"},
				SubtractMode: true,
			},
		},
		// Returns an alias-not-found validation error when looking up an alias in a nil map.
		{
			name:     "missing alias",
			filter:   "@foobar",
			allowAny: false,
			want: &SetFilterParseResult{
				ValidationError: "alias `foobar` was not found",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSetFilter(tc.filter, nil, tc.allowAny, true, false)

			if err != nil {
				t.Fatalf("ParseSetFilter() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ParseSetFilter() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSetFilterParseResultAdditivesWithQuotes verifies double-quote wrapping of Additives across non-empty, empty, and nil slices.
func TestSetFilterParseResultAdditivesWithQuotes(t *testing.T) {
	testCases := []struct {
		name   string
		result *SetFilterParseResult
		want   []string
	}{
		// Wraps each additive item in double quotes while preserving order.
		{
			name:   "non-empty additives",
			result: &SetFilterParseResult{Additives: []string{"foo", "bar"}},
			want:   []string{`"foo"`, `"bar"`},
		},
		// Returns a non-nil empty slice when Additives is empty.
		{
			name:   "empty additives",
			result: &SetFilterParseResult{Additives: []string{}},
			want:   []string{},
		},
		// Returns a non-nil empty slice when Additives is nil.
		{
			name:   "nil additives",
			result: &SetFilterParseResult{},
			want:   []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.result.AdditivesWithQuotes()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("AdditivesWithQuotes() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSetFilterParseResultSubtractivesWithQuotes verifies double-quote wrapping of Subtractives across non-empty, empty, and nil slices.
func TestSetFilterParseResultSubtractivesWithQuotes(t *testing.T) {
	testCases := []struct {
		name   string
		result *SetFilterParseResult
		want   []string
	}{
		// Wraps each subtractive item in double quotes while preserving order.
		{
			name:   "non-empty subtractives",
			result: &SetFilterParseResult{Subtractives: []string{"foo", "bar"}},
			want:   []string{`"foo"`, `"bar"`},
		},
		// Returns a non-nil empty slice when Subtractives is empty.
		{
			name:   "empty subtractives",
			result: &SetFilterParseResult{Subtractives: []string{}},
			want:   []string{},
		},
		// Returns a non-nil empty slice when Subtractives is nil.
		{
			name:   "nil subtractives",
			result: &SetFilterParseResult{},
			want:   []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.result.SubtractivesWithQuotes()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SubtractivesWithQuotes() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
