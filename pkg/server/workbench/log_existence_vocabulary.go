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

package workbench

import "strings"

// khiVocabulary holds KHI's own fixed Web UI, MCP tool, MCP parameter, and CEL identifiers
// that legitimately appear in troubleshooting reports without occurring in raw cluster logs.
var khiVocabulary = map[string]struct{}{
	// MCP and Web UI parameters and fields.
	"inspectionId":                       {},
	"inspectionIds":                      {},
	"timelineId":                         {},
	"timelineIds":                        {},
	"logId":                              {},
	"revisionIndex":                      {},
	"sceneId":                            {},
	"parentSceneId":                      {},
	"timelineQuery":                      {},
	"timelineExclusionQuery":             {},
	"logQuery":                           {},
	"startTime":                          {},
	"endTime":                            {},
	"maxDepth":                           {},
	"maxNodes":                           {},
	"maxTimelines":                       {},
	"maxSampleLogs":                      {},
	"excludeTimelinesWithoutLogs":        {},
	"includeManagedFields":               {},
	"logType":                            {},
	"timelineType":                       {},
	"severity":                           {},
	"pageSize":                           {},
	"pageToken":                          {},
	"byteOffset":                         {},
	"filter":                             {},
	"annotations":                        {},
	"paletteId":                          {},
	"report":                             {},
	"reportUploadId":                     {},
	"timezoneShiftHours":                 {},
	"inspectionTypeId":                   {},
	"enabledFeatureIds":                  {},
	"fieldId":                            {},
	"timeoutSeconds":                     {},
	"waitSeconds":                        {},
	"folderId":                           {},
	"entryId":                            {},
	"transferId":                         {},
	"conflictPolicy":                     {},
	"remoteEntryId":                      {},
	"remoteUri":                          {},
	"clearLayers":                        {},
	"removeIds":                          {},
	"rowHighlights":                      {},
	"dimUnlistedRows":                    {},
	"diffExcerpts":                       {},
	"manifestExcerpts":                   {},
	"logExcerpts":                        {},
	"imageUrl":                           {},
	"interactiveUrl":                     {},
	"filter.timelineQuery":               {},
	"filter.timelineExclusionQuery":      {},
	"filter.logQuery":                    {},
	"filter.startTime":                   {},
	"filter.endTime":                     {},
	"filter.excludeTimelinesWithoutLogs": {},

	// KHI MCP tool names.
	"search_timelines":           {},
	"search_logs":                {},
	"get_timeline_logs":          {},
	"get_log":                    {},
	"get_resource_revisions":     {},
	"get_resource_manifest":      {},
	"get_resource_diff":          {},
	"render_timelines":           {},
	"validate_report":            {},
	"create_inspection":          {},
	"update_inspection_features": {},
	"dry_run_inspection":         {},
	"request_file_upload":        {},
	"run_inspection":             {},
	"wait_inspection":            {},
	"cancel_inspection":          {},
	"export_inspection":          {},
	"list_remote_files":          {},
	"import_remote_inspection":   {},
	"save_inspection_to_remote":  {},
	"wait_remote_transfer":       {},
	"cancel_remote_transfer":     {},

	// KHI-specific CEL function names.
	"revision_body": {},
	"minSeverity":   {},
	"hasSeverity":   {},
}

type validationAllowlist struct {
	inspectionIDs map[string]struct{}
	metadataTerms map[string]struct{}
}

func newValidationAllowlist(vctx ValidationContext) *validationAllowlist {
	inspectionIDs := make(map[string]struct{}, len(vctx.InspectionIDs))
	for _, raw := range vctx.InspectionIDs {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			inspectionIDs[trimmed] = struct{}{}
		}
	}
	metadataTerms := make(map[string]struct{}, len(vctx.MetadataTerms))
	for _, raw := range vctx.MetadataTerms {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			metadataTerms[trimmed] = struct{}{}
		}
	}
	return &validationAllowlist{
		inspectionIDs: inspectionIDs,
		metadataTerms: metadataTerms,
	}
}

func (a *validationAllowlist) allows(text string) bool {
	if _, ok := a.inspectionIDs[text]; ok {
		return true
	}
	if _, ok := a.metadataTerms[text]; ok {
		return true
	}
	if _, ok := khiVocabulary[text]; ok {
		return true
	}
	if isKHISessionURL(text) || isKHIResourceURI(text, a.inspectionIDs) {
		return true
	}
	return isKHICELHelperToken(text)
}

func isKHISessionURL(text string) bool {
	if strings.ContainsAny(text, " \t\r\n") {
		return false
	}
	rest, ok := strings.CutPrefix(text, "/session/")
	return ok && rest != ""
}

func isKHIResourceURI(text string, inspectionIDs map[string]struct{}) bool {
	switch text {
	case "khi://inspections", "khi://inspection-types", "khi://remote-storage":
		return true
	}
	id, ok := strings.CutPrefix(text, "khi://inspections/")
	if !ok || strings.Contains(id, "/") {
		return false
	}
	if isPlaceholderToken(id) {
		return true
	}
	_, exists := inspectionIDs[id]
	return exists
}

func isKHICELHelperToken(text string) bool {
	if inner, ok := unwrapDelimiters(text, "path[", "]"); ok {
		return isCELPathArg(inner)
	}
	name, args, ok := parseCELCall(text)
	if !ok {
		return false
	}
	switch name {
	case "minSeverity":
		return isCELSeverityArg(args)
	case "hasSeverity":
		return isCELSeverityArg(args) || isCELSeverityListArg(args)
	case "match", "M", "body", "B", "revision_body", "RB":
		return isCELDocArgs(args)
	default:
		return false
	}
}

func parseCELCall(text string) (string, string, bool) {
	openIdx := strings.IndexByte(text, '(')
	if openIdx < 0 || text[len(text)-1] != ')' {
		return "", "", false
	}
	return text[:openIdx], strings.TrimSpace(text[openIdx+1 : len(text)-1]), true
}

func isCELPathArg(inner string) bool {
	trimmed := strings.TrimSpace(inner)
	if isPlaceholderToken(trimmed) {
		return true
	}
	unquoted, quoted := unwrapMatchingQuotes(trimmed)
	if !quoted {
		return false
	}
	return isPlaceholderToken(unquoted) || isValidFieldKey(unquoted)
}

func isCELSeverityArg(arg string) bool {
	if arg == "" || isPlaceholderToken(arg) {
		return true
	}
	return isCELSeverityConstant(arg)
}

func isCELSeverityListArg(arg string) bool {
	inner, ok := unwrapDelimiters(arg, "[", "]")
	if !ok {
		return false
	}
	parts := strings.Split(inner, ",")
	for _, part := range parts {
		if !isCELSeverityConstant(strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

func isCELSeverityConstant(s string) bool {
	switch s {
	case "UNKNOWN", "INFO", "WARNING", "ERROR", "FATAL":
		return true
	default:
		return false
	}
}

func isCELDocArgs(args string) bool {
	if args == "" {
		return true
	}
	parts := strings.Split(args, ",")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if isPlaceholderToken(trimmed) {
			continue
		}
		unquoted, quoted := unwrapMatchingQuotes(trimmed)
		if !quoted || !isPlaceholderToken(unquoted) {
			return false
		}
	}
	return true
}

func isPlaceholderToken(s string) bool {
	if s == "..." {
		return true
	}
	if len(s) < 3 {
		return false
	}
	open, closeChar := s[0], s[len(s)-1]
	if (open == '<' && closeChar == '>') || (open == '{' && closeChar == '}') {
		return !strings.ContainsAny(s[1:len(s)-1], " \t\r\n<>{}")
	}
	return false
}

func unwrapDelimiters(s, prefix, suffix string) (string, bool) {
	rest, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return "", false
	}
	inner, ok := strings.CutSuffix(rest, suffix)
	if !ok {
		return "", false
	}
	return inner, true
}

func unwrapMatchingQuotes(s string) (string, bool) {
	if len(s) < 2 {
		return s, false
	}
	if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1], true
	}
	return s, false
}
