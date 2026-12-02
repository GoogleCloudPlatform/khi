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

package rule

import (
	"regexp"
	"strings"
)

// AAAPhaseCommentReason describes a standalone Arrange, Act, or Assert phase-label comment violation.
const AAAPhaseCommentReason = "redundant standalone Arrange/Act/Assert phase-label comment; separate phases with blank lines instead"

var aaaPhaseCommentPattern = regexp.MustCompile(`(?i)^\s*(Arrange|Act|Assert)\s*[.:]?\s*$`)

// IsStandaloneAAAPhaseComment reports whether rawComment is a standalone // or single-line /* */ comment containing only Arrange, Act, or Assert with optional trailing period or colon (case-insensitive).
func IsStandaloneAAAPhaseComment(rawComment string) bool {
	if body, ok := strings.CutPrefix(rawComment, "//"); ok {
		return aaaPhaseCommentPattern.MatchString(body)
	}
	inner, ok := strings.CutPrefix(rawComment, "/*")
	if !ok {
		return false
	}
	inner, ok = strings.CutSuffix(inner, "*/")
	if !ok || strings.ContainsRune(inner, '\n') {
		return false
	}
	return aaaPhaseCommentPattern.MatchString(inner)
}
