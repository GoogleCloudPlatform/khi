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
	"strings"
	"time"
)

// TimeRangeQuerySection returns a Cloud Logging query snippet for a given time range.
func TimeRangeQuerySection(startTime time.Time, endTime time.Time, includeEnd bool) string {
	endEqual := ""
	if includeEnd {
		endEqual = "="
	}
	format := "2006-01-02T15:04:05-0700"
	return fmt.Sprintf(`timestamp >= "%s"
timestamp <%s "%s"`, startTime.Format(format), endEqual, endTime.Format(format))
}

// ToLowerForStringArray converts all strings in a slice to lowercase.
func ToLowerForStringArray(source []string) []string {
	result := make([]string, 0, len(source))
	for _, element := range source {
		result = append(result, strings.ToLower(element))
	}
	return result
}

// WrapDoubleQuoteForStringArray wraps each string in a slice with double quotes.
func WrapDoubleQuoteForStringArray(source []string) []string {
	result := make([]string, 0, len(source))
	for _, element := range source {
		result = append(result, fmt.Sprintf(`"%s"`, element))
	}
	return result
}

// SplitToChildGroups divides input into non-aliasing child slices of at most maxCount elements each.
// It returns an empty slice when input is empty or maxCount is non-positive.
func SplitToChildGroups[T any](input []T, maxCount int) [][]T {
	if maxCount <= 0 || len(input) == 0 {
		return [][]T{}
	}
	groupCount := (len(input)-1)/maxCount + 1
	result := make([][]T, 0, groupCount)
	for i := 0; i < len(input); {
		size := min(maxCount, len(input)-i)
		end := i + size
		group := make([]T, size)
		copy(group, input[i:end])
		result = append(result, group)
		i = end
	}
	return result
}
