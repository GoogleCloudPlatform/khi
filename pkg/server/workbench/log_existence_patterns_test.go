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
	"regexp"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type patternCompileWant struct {
	RuleName string
	Pattern  string
	OK       bool
}

// TestCompileSpanPattern verifies default rewrite rules, precedence order, capture escaping, and rejection of unconstrained spans.
func TestCompileSpanPattern(t *testing.T) {
	rules := defaultSpanPatternRules()
	testCases := []struct {
		name    string
		span    string
		want    patternCompileWant
		matches []string
		misses  []string
	}{
		// Rewrites a wildcard glob with a 3+ rune literal prefix into a token-bounded RE2 pattern.
		{
			name: "wildcard glob prefix",
			span: "frontend-pod-*",
			want: patternCompileWant{
				RuleName: "wildcard-glob",
				Pattern:  `frontend-pod-[A-Za-z0-9-_./:]*`,
				OK:       true,
			},
			matches: []string{"Pod frontend-pod-7f8b9c started"},
			misses:  []string{"Pod backend-pod-7f8b9c started"},
		},
		// Rewrites a leading-asterisk wildcard glob without dropping the leading class or appending a trailing class after the final literal segment.
		{
			name: "wildcard glob suffix",
			span: "*-pool-1",
			want: patternCompileWant{
				RuleName: "wildcard-glob",
				Pattern:  `[A-Za-z0-9-_./:]*-pool-1`,
				OK:       true,
			},
			matches: []string{"node-pool-1"},
			misses:  []string{"node-pool-2"},
		},
		// Collapses consecutive asterisks while keeping a single token character class.
		{
			name: "wildcard glob collapses consecutive asterisks",
			span: "node-**",
			want: patternCompileWant{
				RuleName: "wildcard-glob",
				Pattern:  `node-[A-Za-z0-9-_./:]*`,
				OK:       true,
			},
			matches: []string{"node-pool-1"},
			misses:  []string{"worker-pool-1"},
		},
		// Keeps wildcard-glob ahead of slash-pair when a slash-delimited token contains an asterisk.
		{
			name: "wildcard glob precedes slash pair",
			span: "default/frontend-pod-*",
			want: patternCompileWant{
				RuleName: "wildcard-glob",
				Pattern:  `default/frontend-pod-[A-Za-z0-9-_./:]*`,
				OK:       true,
			},
			matches: []string{"default/frontend-pod-abc"},
			misses: []string{`namespace: default
name: frontend-pod-abc`},
		},
		// Rewrites key=value into a single-line pattern matching YAML key: value and literal key=value.
		{
			name: "key-value with 2-rune value",
			span: "app=db",
			want: patternCompileWant{
				RuleName: "key-value",
				Pattern:  `app.*db`,
				OK:       true,
			},
			matches: []string{"app: db", `app: "db"`, "app=db"},
			misses: []string{`app:
  name: db`, "db: app"},
		},
		// Allows 1-rune values in key=value when the key supplies at least 3 runes for trigram narrowing.
		{
			name: "key-value with 1-rune value",
			span: "replicas=0",
			want: patternCompileWant{
				RuleName: "key-value",
				Pattern:  `replicas.*0`,
				OK:       true,
			},
			matches: []string{"replicas: 0", "replicas=0"},
			misses:  []string{"replicas: 1"},
		},
		// Matches key-value before slash-pair for namespaced Kubernetes labels and escapes regex dots.
		{
			name: "namespaced label prefers key-value over slash-pair",
			span: "app.kubernetes.io/name=store-web",
			want: patternCompileWant{
				RuleName: "key-value",
				Pattern:  `app\.kubernetes\.io/name.*store-web`,
				OK:       true,
			},
			matches: []string{"app.kubernetes.io/name: store-web"},
			misses:  []string{"appXkubernetesXio/name: store-web"},
		},
		// Escapes regex metacharacters and literal dollar placeholders in a single pass without double expansion.
		{
			name: "key-value escapes metacharacters and dollar placeholders",
			span: "foo[0]$2=bar(1)$1",
			want: patternCompileWant{
				RuleName: "key-value",
				Pattern:  `foo\[0\]\$2.*bar\(1\)\$1`,
				OK:       true,
			},
			matches: []string{"foo[0]$2: bar(1)$1"},
			misses:  []string{"foo0: bar1"},
		},
		// Rewrites a 2-part slash notation into an order-insensitive multiline pattern for Kubernetes YAML.
		{
			name: "slash-pair matches forward and reversed YAML order",
			span: "default/my-pod",
			want: patternCompileWant{
				RuleName: "slash-pair",
				Pattern:  `(?s)(?:default.*my-pod|my-pod.*default)`,
				OK:       true,
			},
			matches: []string{
				`namespace: default
  name: my-pod`,
				`name: my-pod
  namespace: default`,
			},
			misses: []string{`namespace: kube-system
  name: my-pod`},
		},
		// Rewrites a 2-part slash notation with one 2-rune segment using the longer segment for trigrams.
		{
			name: "slash-pair with short segment",
			span: "default/db",
			want: patternCompileWant{
				RuleName: "slash-pair",
				Pattern:  `(?s)(?:default.*db|db.*default)`,
				OK:       true,
			},
			matches: []string{`name: db
namespace: default`},
			misses: []string{`name: api
namespace: default`},
		},
		// Rewrites a 3+ part slash path into an ordered multiline pattern.
		{
			name: "slash-path with three parts",
			span: "apps/v1/Deployment",
			want: patternCompileWant{
				RuleName: "slash-path",
				Pattern:  `(?s)apps.*v1.*Deployment`,
				OK:       true,
			},
			matches: []string{`apiVersion: apps/v1
kind: Deployment`},
			misses: []string{`kind: Deployment
apiVersion: apps/v1`},
		},
		// Rewrites a dotted YAML field path into ordered colon-suffixed keys while stripping leading $. and subscripts.
		{
			name: "dotted-field-path strips dollar prefix and subscripts",
			span: "$.spec.containers[0].resources[*].memory",
			want: patternCompileWant{
				RuleName: "dotted-field-path",
				Pattern:  `(?s)spec:.*containers:.*resources:.*memory:`,
				OK:       true,
			},
			matches: []string{`spec:
  containers:
    - resources:
        memory: 512Mi`},
			misses: []string{`memory: 512Mi
spec:`},
		},
		// Rejects wildcard globs without any 3-rune literal run so they cannot trigger full scans.
		{
			name: "unconstrained glob rejected",
			span: "wo*er",
		},
		// Rejects all-asterisk globs.
		{
			name: "all-asterisk glob rejected",
			span: "***",
		},
		// Rejects globs containing disallowed characters such as parentheses.
		{
			name: "glob with invalid character rejected",
			span: "foo*(bar)",
		},
		// Rejects key=value when neither side has at least 3 runes.
		{
			name: "unconstrained key-value rejected",
			span: "ab=cd",
		},
		// Rejects key=value with a 1-rune key.
		{
			name: "single-rune key in key-value rejected",
			span: "x=nginx",
		},
		// Rejects comparison operators containing equals signs.
		{
			name: "not-equal comparison rejected",
			span: "app!=nginx",
		},
		// Rejects slash pairs when neither segment has at least 3 runes.
		{
			name: "unconstrained slash-pair rejected",
			span: "v1/v2",
		},
		// Rejects slash pairs containing a 1-rune segment.
		{
			name: "single-rune segment in slash-pair rejected",
			span: "default/a",
		},
		// Rejects slash paths with whitespace or a 1-rune segment or only two non-empty segments.
		{
			name: "slash-path with short segment rejected",
			span: "apps/v/Deployment",
		},
		// Rejects slash paths containing whitespace.
		{
			name: "slash-path with whitespace rejected",
			span: "apps/v1/Deployment name",
		},
		// Rejects trailing-slash spans with fewer than three non-empty segments.
		{
			name: "trailing-slash two-segment path rejected",
			span: "default/pod/",
		},
		// Rejects plain dotted IPv4 addresses because segments start with digits.
		{
			name: "ipv4 address rejected by dotted-field-path",
			span: "10.23.45.67",
		},
		// Rejects malformed dotted field paths with invalid subscripts or spaces.
		{
			name: "malformed dotted subscript rejected",
			span: "spec.containers[abc].name",
		},
		// Rejects dotted paths containing empty segments or trailing characters after subscripts.
		{
			name: "dotted path trailing char after subscript rejected",
			span: "spec.containers[0]x.name",
		},
		// Rejects dotted paths containing empty bracket subscripts.
		{
			name: "dotted path empty subscript rejected",
			span: "spec.containers[].name",
		},
		// Rejects dotted paths containing whitespace.
		{
			name: "dotted path with whitespace rejected",
			span: "spec. containers",
		},
		// Leaves plain literals without a rewrite rule untouched.
		{
			name: "plain literal returns not ok",
			span: "frontend-pod-7f8b9c",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			compiled, ok := compileSpanPattern(tc.span, rules)
			got := patternCompileWant{
				RuleName: compiled.ruleName,
				Pattern:  compiled.pattern,
				OK:       ok,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("compileSpanPattern(%q) mismatch (-want +got):\n%s", tc.span, diff)
			}
			if !ok {
				return
			}
			for _, sample := range tc.matches {
				if !compiled.re.MatchString(sample) {
					t.Errorf("pattern %q MatchString(%q) = false, want true", compiled.pattern, sample)
				}
			}
			for _, sample := range tc.misses {
				if compiled.re.MatchString(sample) {
					t.Errorf("pattern %q MatchString(%q) = true, want false", compiled.pattern, sample)
				}
			}
		})
	}
}

// TestCompileSpanPattern_CustomRules verifies custom rule registration and rejection of invalid or unconstrained generated regexes.
func TestCompileSpanPattern_CustomRules(t *testing.T) {
	testCases := []struct {
		name    string
		span    string
		rules   []spanPatternRule
		want    patternCompileWant
		matches []string
		misses  []string
	}{
		// Supports registering a custom template rule ahead of other rules without modifying the matching engine.
		{
			name: "custom rule rewrites matching span",
			span: "HTTP 404",
			rules: []spanPatternRule{
				newQuotedTemplateRule("http-status", regexp.MustCompile(`^HTTP ([0-9]{3})$`), `status.*$1`),
			},
			want: patternCompileWant{
				RuleName: "http-status",
				Pattern:  `status.*404`,
				OK:       true,
			},
			matches: []string{"http.status: 404"},
			misses:  []string{"http.status: 500"},
		},
		// Rejects an invalid RE2 expression produced by a custom rule instead of panicking.
		{
			name: "invalid regex returned by rule is rejected",
			span: "anything",
			rules: []spanPatternRule{
				newQuotedTemplateRule("broken", regexp.MustCompile(`^(.+)$`), `[$1`),
			},
		},
		// Rejects an unconstrained alternation produced by a custom rule where one branch lacks a 3-rune literal.
		{
			name: "unconstrained alternation returned by rule is rejected",
			span: "foo",
			rules: []spanPatternRule{
				newQuotedTemplateRule("too-broad", regexp.MustCompile(`^(.+)$`), `(?:$1|a)`),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			compiled, ok := compileSpanPattern(tc.span, tc.rules)
			got := patternCompileWant{
				RuleName: compiled.ruleName,
				Pattern:  compiled.pattern,
				OK:       ok,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("compileSpanPattern(%q) mismatch (-want +got):\n%s", tc.span, diff)
			}
			if !ok {
				return
			}
			for _, sample := range tc.matches {
				if !compiled.re.MatchString(sample) {
					t.Errorf("pattern %q MatchString(%q) = false, want true", compiled.pattern, sample)
				}
			}
			for _, sample := range tc.misses {
				if compiled.re.MatchString(sample) {
					t.Errorf("pattern %q MatchString(%q) = true, want false", compiled.pattern, sample)
				}
			}
		})
	}
}

// TestIsTrigramConstrained verifies that universal or unparseable regexes are rejected while trigram-constrained patterns pass.
func TestIsTrigramConstrained(t *testing.T) {
	testCases := []struct {
		name    string
		pattern string
		want    bool
	}{
		// Rejects an empty pattern.
		{name: "empty pattern", pattern: "", want: false},
		// Rejects a match-all wildcard pattern.
		{name: "match-all pattern", pattern: ".*", want: false},
		// Rejects an unparseable regex pattern.
		{name: "invalid regex", pattern: "[invalid", want: false},
		// Rejects concatenation of literals shorter than 3 runes.
		{name: "short literals only", pattern: `ab.*cd`, want: false},
		// Rejects alternation when any branch is unconstrained.
		{name: "alternation with unconstrained branch", pattern: `(?:foo|ab)`, want: false},
		// Accepts concatenation containing at least one 3-rune literal.
		{name: "contains 3-rune literal", pattern: `app.*db`, want: true},
		// Accepts alternation when every branch contains a 3-rune literal.
		{name: "all alternation branches constrained", pattern: `(?s)(?:default.*db|db.*default)`, want: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTrigramConstrained(tc.pattern); got != tc.want {
				t.Errorf("isTrigramConstrained(%q) = %v, want %v", tc.pattern, got, tc.want)
			}
		})
	}
}
