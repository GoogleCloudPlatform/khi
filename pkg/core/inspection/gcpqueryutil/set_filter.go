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
	"regexp"
	"slices"
	"strings"
)

var validElementRegex = regexp.MustCompile(`^[@a-zA-Z0-9\-_]+$`)

// SetFilterAliasToItemsMap maps alias names (without the leading @) to their expanded filter item lists.
type SetFilterAliasToItemsMap = map[string][]string

// SetFilterParseResult holds the parsed additive items, subtractive items, mode, and any validation error from a set filter.
type SetFilterParseResult struct {
	// Additives holds the list of items explicitly included by the filter, sorted before optional lowercase conversion.
	Additives []string
	// Subtractives holds the list of items excluded by the filter, sorted before optional lowercase conversion.
	Subtractives []string
	// ValidationError describes a syntax or alias lookup error when the filter string is invalid.
	ValidationError string
	// SubtractMode indicates whether the filter matches anything except Subtractives (when @any is specified) instead of additive matching.
	SubtractMode bool
}

type setFilterAccumulator struct {
	aliases       SetFilterAliasToItemsMap
	allowAny      bool
	allowSubtract bool
	additives     map[string]struct{}
	subtractives  map[string]struct{}
	containsAny   bool
}

// ParseSetFilter parses a space-separated set filter string using the given aliases and matching options.
// Elements support additive items (`item`), subtractive items (`-item`), alias expansions (`@alias` or `-@alias`), and `@any` when allowAny is true.
func ParseSetFilter(filter string, aliases SetFilterAliasToItemsMap, allowAny bool, allowSubtract bool, convertToLowerCase bool) (*SetFilterParseResult, error) {
	elements, validationErr := splitAndValidateFilterElements(filter)
	if validationErr != "" {
		return &SetFilterParseResult{ValidationError: validationErr}, nil
	}
	accumulator := &setFilterAccumulator{
		aliases:       aliases,
		allowAny:      allowAny,
		allowSubtract: allowSubtract,
		additives:     map[string]struct{}{},
		subtractives:  map[string]struct{}{},
	}
	for _, element := range elements {
		if element == "" {
			continue
		}
		if validationErr := accumulator.applyElement(element); validationErr != "" {
			return &SetFilterParseResult{ValidationError: validationErr}, nil
		}
	}
	return accumulator.buildResult(convertToLowerCase), nil
}

// AdditivesWithQuotes returns each additive filter item wrapped in double quotes.
func (r *SetFilterParseResult) AdditivesWithQuotes() []string {
	return WrapDoubleQuoteForStringArray(r.Additives)
}

// SubtractivesWithQuotes returns each subtractive filter item wrapped in double quotes.
func (r *SetFilterParseResult) SubtractivesWithQuotes() []string {
	return WrapDoubleQuoteForStringArray(r.Subtractives)
}

func (a *setFilterAccumulator) applyElement(element string) string {
	negated := false
	if element[0] == '-' {
		if !a.allowSubtract {
			return "Subtract filter is not supported in this filter"
		}
		negated = true
		element = element[1:]
		if len(element) == 0 {
			return "Unexpected filter element `-`. Expecting item or alias after `-`."
		}
	}
	if element[0] == '@' {
		return a.applyAlias(element[1:], negated)
	}
	a.recordItem(element, negated)
	return ""
}

func (a *setFilterAccumulator) applyAlias(aliasName string, negated bool) string {
	if a.allowAny && aliasName == "any" {
		if negated {
			return "Unsupported filter element `-@any`"
		}
		a.containsAny = true
		return ""
	}
	aliasMembers, found := a.aliases[aliasName]
	if !found {
		return fmt.Sprintf("alias `%s` was not found", aliasName)
	}
	for _, aliasMember := range aliasMembers {
		a.recordItem(aliasMember, negated)
	}
	return ""
}

func (a *setFilterAccumulator) recordItem(item string, negated bool) {
	if negated {
		a.subtractives[item] = struct{}{}
		return
	}
	a.additives[item] = struct{}{}
}

func (a *setFilterAccumulator) buildResult(convertToLowerCase bool) *SetFilterParseResult {
	result := &SetFilterParseResult{
		Additives:    []string{},
		Subtractives: []string{},
		SubtractMode: a.containsAny,
	}
	if a.containsAny {
		// In subtract mode, additive elements cancel matching exclusions.
		result.Subtractives = subtractAndSortKeys(a.subtractives, a.additives)
	} else {
		// In additive mode, subtractive elements cancel matching inclusions.
		result.Additives = subtractAndSortKeys(a.additives, a.subtractives)
	}
	if convertToLowerCase {
		result.Additives = ToLowerForStringArray(result.Additives)
		result.Subtractives = ToLowerForStringArray(result.Subtractives)
	}
	return result
}

func splitAndValidateFilterElements(filter string) ([]string, string) {
	elements := strings.Split(filter, " ")
	for i := range elements {
		elements[i] = strings.TrimSpace(elements[i])
		if elements[i] != "" && !validElementRegex.MatchString(elements[i]) {
			return nil, "filter value must be whitespace split series of [a-zA-Z0-9\\-_]+"
		}
	}
	return elements, ""
}

func subtractAndSortKeys(base, exclude map[string]struct{}) []string {
	result := make([]string, 0, len(base))
	for key := range base {
		if _, excluded := exclude[key]; !excluded {
			result = append(result, key)
		}
	}
	slices.SortFunc(result, strings.Compare)
	return result
}
