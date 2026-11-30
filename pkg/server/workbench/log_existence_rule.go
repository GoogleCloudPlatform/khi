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

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	// RuleIDLogExistence identifies the validation rule that checks whether inline code spans exist in the inspection logs.
	RuleIDLogExistence = "log-existence"
	isoDateClockToken  = `(?:20\d{2}-\d{2}-\d{2}[T ])?(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d(?:\.\d{1,9})?)?(?:Z| UTC|UTC|[+-](?:[01]\d|2[0-3]):[0-5]\d)?`
)

var (
	_ ValidationRule = (*LogExistenceRule)(nil)

	utcTimeRangePattern = regexp.MustCompile(`^` + isoDateClockToken + `\s*(?:–|—|-|\.\.|to)\s*` + isoDateClockToken + `$`)

	standardK8sKindNames = map[string]struct{}{
		"AuthorizationPolicy":            {},
		"BackendConfig":                  {},
		"CertificateSigningRequest":      {},
		"Cluster":                        {},
		"ClusterRole":                    {},
		"ClusterRoleBinding":             {},
		"ConfigMap":                      {},
		"Container":                      {},
		"ControllerRevision":             {},
		"CronJob":                        {},
		"CustomResourceDefinition":       {},
		"DaemonSet":                      {},
		"Deployment":                     {},
		"DestinationRule":                {},
		"EndpointSlice":                  {},
		"Endpoints":                      {},
		"EphemeralContainer":             {},
		"Event":                          {},
		"FrontendConfig":                 {},
		"Gateway":                        {},
		"HTTPRoute":                      {},
		"HorizontalPodAutoscaler":        {},
		"Ingress":                        {},
		"IngressClass":                   {},
		"InitContainer":                  {},
		"Job":                            {},
		"Lease":                          {},
		"LimitRange":                     {},
		"ManagedCertificate":             {},
		"MutatingWebhookConfiguration":   {},
		"Namespace":                      {},
		"NetworkPolicy":                  {},
		"Node":                           {},
		"NodePool":                       {},
		"PeerAuthentication":             {},
		"PersistentVolume":               {},
		"PersistentVolumeClaim":          {},
		"Pod":                            {},
		"PodDisruptionBudget":            {},
		"PodTemplate":                    {},
		"PriorityClass":                  {},
		"ReplicaSet":                     {},
		"ReplicationController":          {},
		"ResourceQuota":                  {},
		"Role":                           {},
		"RoleBinding":                    {},
		"RuntimeClass":                   {},
		"Secret":                         {},
		"Service":                        {},
		"ServiceAccount":                 {},
		"ServiceEntry":                   {},
		"StatefulSet":                    {},
		"StorageClass":                   {},
		"ValidatingWebhookConfiguration": {},
		"VerticalPodAutoscaler":          {},
		"VirtualService":                 {},
	}

	k8sManifestRootSegments = map[string]struct{}{
		"$":                             {},
		"affinity":                      {},
		"behavior":                      {},
		"conditions":                    {},
		"containerStatuses":             {},
		"containers":                    {},
		"data":                          {},
		"disruptionsAllowed":            {},
		"dnsConfig":                     {},
		"dnsPolicy":                     {},
		"egress":                        {},
		"env":                           {},
		"envFrom":                       {},
		"ephemeralContainers":           {},
		"imagePullSecrets":              {},
		"ingress":                       {},
		"initContainerStatuses":         {},
		"initContainers":                {},
		"lifecycle":                     {},
		"limits":                        {},
		"livenessProbe":                 {},
		"maxUnavailable":                {},
		"metadata":                      {},
		"metrics":                       {},
		"minAvailable":                  {},
		"namespaceSelector":             {},
		"nodeSelector":                  {},
		"podSelector":                   {},
		"policyTypes":                   {},
		"ports":                         {},
		"readinessProbe":                {},
		"requests":                      {},
		"resources":                     {},
		"restartPolicy":                 {},
		"roleRef":                       {},
		"rollingUpdate":                 {},
		"rules":                         {},
		"scaleTargetRef":                {},
		"securityContext":               {},
		"selector":                      {},
		"serviceAccountName":            {},
		"spec":                          {},
		"startupProbe":                  {},
		"status":                        {},
		"strategy":                      {},
		"stringData":                    {},
		"subjects":                      {},
		"subsets":                       {},
		"template":                      {},
		"terminationGracePeriodSeconds": {},
		"tolerations":                   {},
		"topologySpreadConstraints":     {},
		"updateStrategy":                {},
		"volumeClaimTemplates":          {},
		"volumeMounts":                  {},
		"volumes":                       {},
	}
)

// LogExistenceRule verifies that inline code spans in a Markdown report exist in the inspection logs.
type LogExistenceRule struct{}

type spanValidationOutcome struct {
	grounded bool
	message  string
}

type logTermMatcher struct {
	index        *SearchIndex
	inspectionID string
	serializer   *khifilev6model.DirectYAMLSerializer
	termCache    map[string]bool
	yamlCache    map[uint32]string
}

// NewLogExistenceRule creates a new LogExistenceRule.
func NewLogExistenceRule() *LogExistenceRule {
	return &LogExistenceRule{}
}

// ID returns the rule identifier.
func (r *LogExistenceRule) ID() string {
	return RuleIDLogExistence
}

// Description returns a short summary of the rule.
func (r *LogExistenceRule) Description() string {
	return "Inline code spans (`...`) must exist in the inspection logs."
}

// Validate checks every inline code span in report against the workbench's search index and trigram index.
func (r *LogExistenceRule) Validate(ctx context.Context, report string, wb *Workbench) ([]ValidationFinding, error) {
	index, _, err := wb.readyIndex()
	if err != nil {
		return nil, err
	}
	spans := md.ExtractInlineCodeSpans(report)
	if len(spans) == 0 {
		return nil, nil
	}

	matcher := newLogTermMatcher(index, wb.InspectionID())
	spanCache := make(map[string]spanValidationOutcome)
	var findings []ValidationFinding

	for _, span := range spans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		outcome, ok := spanCache[span.Text]
		if !ok {
			outcome = matcher.evaluateSpan(span.Text)
			spanCache[span.Text] = outcome
		}
		if !outcome.grounded {
			findings = append(findings, ValidationFinding{
				RuleID:  r.ID(),
				Line:    span.Line,
				Target:  span.Text,
				Message: outcome.message,
			})
		}
	}

	return findings, nil
}

func newLogTermMatcher(index *SearchIndex, inspectionID string) *logTermMatcher {
	return &logTermMatcher{
		index:        index,
		inspectionID: inspectionID,
		serializer:   khifilev6model.NewDirectYAMLSerializer(),
		termCache:    make(map[string]bool),
		yamlCache:    make(map[uint32]string),
	}
}

func (m *logTermMatcher) evaluateSpan(text string) spanValidationOutcome {
	if isSyntheticKHIMetadataSpan(text, m.inspectionID) || m.isTermGrounded(text) {
		return spanValidationOutcome{grounded: true}
	}
	if outcome, handled := m.evaluateCompositeSpan(text); handled {
		return outcome
	}
	return spanValidationOutcome{
		grounded: false,
		message:  "Not found in inspection logs.",
	}
}

func (m *logTermMatcher) evaluateCompositeSpan(text string) (spanValidationOutcome, bool) {
	if strings.ContainsAny(text, " \t\r\n") {
		return spanValidationOutcome{}, false
	}
	var parts []string
	switch {
	case strings.Contains(text, "/"):
		parts = splitNonEmpty(text, "/")
	case strings.Count(text, "=") == 1 && !strings.ContainsAny(text, "<>!~"):
		k, v, _ := strings.Cut(text, "=")
		parts = []string{k, v}
	default:
		return spanValidationOutcome{}, false
	}
	grounded, missing, ok := m.checkCompositeParts(parts)
	if !ok {
		return spanValidationOutcome{}, false
	}
	if grounded {
		return spanValidationOutcome{grounded: true}, true
	}
	return spanValidationOutcome{
		grounded: false,
		message:  formatCompositeMissingMessage(missing),
	}, true
}

// checkCompositeParts checks whether parts form a valid multi-segment expression (at least 2 parts, each >= 2 runes) and verifies each part against the logs.
func (m *logTermMatcher) checkCompositeParts(parts []string) (grounded bool, missing []string, validComposite bool) {
	if len(parts) < 2 {
		return false, nil, false
	}
	for _, p := range parts {
		if utf8.RuneCountInString(p) < 2 {
			return false, nil, false
		}
	}
	for _, p := range parts {
		if !m.isTermGrounded(p) {
			missing = append(missing, p)
		}
	}
	return len(missing) == 0, missing, true
}

// isTermGrounded checks whether term appears in any log summary or serialized log YAML body using the trigram index for candidate filtering.
func (m *logTermMatcher) isTermGrounded(term string) bool {
	if term == "" {
		return true
	}
	if cached, ok := m.termCache[term]; ok {
		return cached
	}

	found := m.searchLogsForTerm(term)
	m.termCache[term] = found
	return found
}

func (m *logTermMatcher) searchLogsForTerm(term string) bool {
	// TrigramIndex is nil when only the base SearchIndex has been built without async indexing;
	// FindCandidateLogs also returns nil when the query is shorter than 3 bytes (no trigrams).
	// In both cases we fall back to scanning all logs.
	if m.index.TrigramIndex != nil {
		if candidates := m.index.TrigramIndex.FindCandidateLogs(regexp.QuoteMeta(term)); candidates != nil {
			it := candidates.Iterator()
			for it.HasNext() {
				logID := it.Next()
				if m.logContainsTerm(m.index.GetLog(logID), term) {
					return true
				}
			}
			return false
		}
	}

	for i := range m.index.Logs {
		if m.logContainsTerm(&m.index.Logs[i], term) {
			return true
		}
	}
	return false
}

func (m *logTermMatcher) logContainsTerm(l *cel.LogData, term string) bool {
	if l == nil || l.ID == 0 {
		return false
	}
	if l.SummaryStringID != 0 {
		summary := m.index.InternPool.ResolveStringFromID(l.SummaryStringID)
		if strings.Contains(summary, term) {
			return true
		}
	}
	if l.BodyStructID != 0 {
		yamlStr, ok := m.resolveStructYAML(l.BodyStructID)
		if ok && strings.Contains(yamlStr, term) {
			return true
		}
	}
	return false
}

func (m *logTermMatcher) resolveStructYAML(structID uint32) (string, bool) {
	if cached, ok := m.yamlCache[structID]; ok {
		return cached, cached != ""
	}
	yamlStr, err := m.serializer.SerializeFlatStruct(structID, m.index.InternPool)
	if err != nil {
		m.yamlCache[structID] = ""
		return "", false
	}
	m.yamlCache[structID] = yamlStr
	return yamlStr, true
}

func splitNonEmpty(s, sep string) []string {
	raw := strings.Split(s, sep)
	parts := make([]string, 0, len(raw))
	for _, p := range raw {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func formatCompositeMissingMessage(missing []string) string {
	if len(missing) == 1 {
		return fmt.Sprintf("Not found in inspection logs (unmatched component: `%s`).", missing[0])
	}
	quoted := make([]string, len(missing))
	for i, item := range missing {
		quoted[i] = "`" + item + "`"
	}
	return fmt.Sprintf("Not found in inspection logs (unmatched components: %s).", strings.Join(quoted, ", "))
}

// isSyntheticKHIMetadataSpan reports whether text is a KHI-generated synthetic identifier, URL,
// pointer expression, wildcard glob, standard Kubernetes kind/manifest field path, or UTC time range
// that does not appear verbatim in raw inspection logs.
func isSyntheticKHIMetadataSpan(text, inspectionID string) bool {
	if inspectionID != "" && text == inspectionID {
		return true
	}
	if isSyntheticURL(text) || isPrefixedSyntheticID(text, "scn_") || isPrefixedSyntheticID(text, "inspection-") {
		return true
	}
	return isKHIPointerExpression(text) ||
		isWildcardGlobSpan(text) ||
		isStandardKubernetesReferenceSpan(text) ||
		utcTimeRangePattern.MatchString(text)
}

func isWildcardGlobSpan(text string) bool {
	if strings.ContainsAny(text, " \t\r\n") || !strings.Contains(text, "*") {
		return false
	}
	hasLiteral := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '/' || c == ':' || c == '*'
		if !isValid {
			return false
		}
		if c != '*' {
			hasLiteral = true
		}
	}
	return hasLiteral
}

func isStandardKubernetesReferenceSpan(text string) bool {
	if _, ok := standardK8sKindNames[text]; ok {
		return true
	}
	return isKubernetesManifestDottedPath(text)
}

func isKubernetesManifestDottedPath(text string) bool {
	if !strings.Contains(text, ".") {
		return false
	}
	parts := strings.Split(text, ".")
	root := strings.SplitN(parts[0], "[", 2)[0]
	if _, ok := k8sManifestRootSegments[root]; !ok {
		return false
	}
	for _, seg := range parts {
		if !isManifestPathSegment(seg) {
			return false
		}
	}
	return true
}

func isManifestPathSegment(seg string) bool {
	if seg == "" {
		return false
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '[' || c == ']' || c == '*'
		if !isValid {
			return false
		}
	}
	return true
}

func isSyntheticURL(text string) bool {
	if strings.ContainsAny(text, " \t\r\n") {
		return false
	}
	for _, prefix := range []string{"http://", "https://", "khi://"} {
		if strings.HasPrefix(text, prefix) && len(text) > len(prefix) {
			return true
		}
	}
	return false
}

func isPrefixedSyntheticID(text, prefix string) bool {
	suffix, ok := strings.CutPrefix(text, prefix)
	if !ok || suffix == "" {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		c := suffix[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !isValid {
			return false
		}
	}
	return true
}

func isKHIPointerExpression(text string) bool {
	// Support both "/" and "," as pointer separators without collapsing empty segments.
	normalized := strings.ReplaceAll(text, ",", "/")
	segments := strings.Split(normalized, "/")
	for _, raw := range segments {
		key, val, ok := strings.Cut(strings.TrimSpace(raw), "=")
		if !ok || !isKHIPointerKey(key) || !isASCIIDigits(val) {
			return false
		}
	}
	return true
}

func isKHIPointerKey(key string) bool {
	switch key {
	case "timelineId", "logId", "revisionIndex":
		return true
	default:
		return false
	}
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
