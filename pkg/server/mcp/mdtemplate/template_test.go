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

package mdtemplate

import (
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"io/fs"
	"math"
	"strings"
	"testing"
	"testing/fstest"
	"text/template"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
)

//go:embed testdata/*.tmpl testdata/*.golden.md
var testdataFS embed.FS

var ignoreMCPUnexported = cmpopts.IgnoreUnexported(
	mcp.CallToolResult{},
	mcp.TextContent{},
	mcp.ReadResourceResult{},
	mcp.ResourceContents{},
)

func TestFormatTime(t *testing.T) {
	testCases := []struct {
		name  string
		input time.Time
		want  string
	}{
		{
			name:  "zero time returns empty string",
			input: time.Time{},
			want:  "",
		},
		{
			name:  "UTC time formatted as RFC3339",
			input: time.Date(2026, time.September, 24, 1, 0, 0, 0, time.UTC),
			want:  "2026-09-24T01:00:00Z",
		},
		{
			name:  "timezone converted to UTC",
			input: time.Date(2026, time.September, 24, 10, 0, 0, 0, time.FixedZone("JST", 9*3600)),
			want:  "2026-09-24T01:00:00Z",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatTime(tc.input)
			if got != tc.want {
				t.Errorf("FormatTime(%v) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestPercent(t *testing.T) {
	testCases := []struct {
		name  string
		input float64
		want  string
	}{
		{
			name:  "zero percent",
			input: 0.0,
			want:  "0%",
		},
		{
			name:  "fraction rounded to nearest integer",
			input: 0.426,
			want:  "43%",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Percent(tc.input)
			if got != tc.want {
				t.Errorf("Percent(%f) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestPageFooter(t *testing.T) {
	testCases := []struct {
		name  string
		token string
		want  string
	}{
		{
			name:  "empty token",
			token: "",
			want:  "",
		},
		{
			name:  "non-empty token",
			token: "token123",
			want:  `pageToken: "token123"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := PageFooter(tc.token)
			if got != tc.want {
				t.Errorf("PageFooter(%q) = %q, want %q", tc.token, got, tc.want)
			}
		})
	}
}

// TestPaginate verifies page slicing, bounds clamping, and page token handling.
func TestPaginate(t *testing.T) {
	items := make([]int, 120)
	for i := 0; i < 120; i++ {
		items[i] = i + 1
	}

	testCases := []struct {
		name            string
		items           []int
		pageSize        int
		defaultPageSize int
		maxPageSize     int
		pageToken       string
		want            PageResult[int]
		wantErr         bool
	}{
		{
			name:            "page 1 of 120 items with pageSize 50",
			items:           items,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       "",
			want: PageResult[int]{
				Items:         items[:50],
				Start:         1,
				End:           50,
				Total:         120,
				NextPageToken: "eyJvZmZzZXQiOjUwfQ",
			},
		},
		{
			name:            "page 2 of 120 items with pageSize 50",
			items:           items,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       "eyJvZmZzZXQiOjUwfQ",
			want: PageResult[int]{
				Items:         items[50:100],
				Start:         51,
				End:           100,
				Total:         120,
				NextPageToken: "eyJvZmZzZXQiOjEwMH0",
			},
		},
		{
			name:            "page 3 of 120 items with pageSize 50 (last page)",
			items:           items,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       "eyJvZmZzZXQiOjEwMH0",
			want: PageResult[int]{
				Items:         items[100:120],
				Start:         101,
				End:           120,
				Total:         120,
				NextPageToken: "",
			},
		},
		{
			name:            "caps at maxPageSize when requested pageSize is too large",
			items:           items,
			pageSize:        200,
			defaultPageSize: 50,
			maxPageSize:     30,
			pageToken:       "",
			want: PageResult[int]{
				Items:         items[:30],
				Start:         1,
				End:           30,
				Total:         120,
				NextPageToken: "eyJvZmZzZXQiOjMwfQ",
			},
		},
		{
			name:            "uses defaultPageSize when pageSize is non-positive",
			items:           items,
			pageSize:        0,
			defaultPageSize: 25,
			maxPageSize:     100,
			pageToken:       "",
			want: PageResult[int]{
				Items:         items[:25],
				Start:         1,
				End:           25,
				Total:         120,
				NextPageToken: "eyJvZmZzZXQiOjI1fQ",
			},
		},
		{
			name:            "returns error for invalid pageToken",
			items:           items,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       "not-base64-json",
			wantErr:         true,
		},
		{
			name:            "empty items slice returns zeroed ranges and no next page token",
			items:           nil,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       "",
			want: PageResult[int]{
				Items: []int(nil),
			},
		},
		{
			name:            "returns error for negative offset pageToken",
			items:           items,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       EncodePageToken(-1),
			wantErr:         true,
		},
		// Clamps startOffset to total and returns an empty slice when offset exceeds total.
		{
			name:            "offset beyond total returns empty slice without next token",
			items:           items,
			pageSize:        50,
			defaultPageSize: 50,
			maxPageSize:     100,
			pageToken:       EncodePageToken(200),
			want: PageResult[int]{
				Items:         []int{},
				Start:         0,
				End:           0,
				Total:         120,
				NextPageToken: "",
			},
		},
		// Avoids signed integer overflow when maxPageSize disables capping and pageSize is math.MaxInt.
		{
			name:            "uncapped math.MaxInt pageSize with non-zero offset clamps to remaining items",
			items:           items,
			pageSize:        math.MaxInt,
			defaultPageSize: 50,
			maxPageSize:     0,
			pageToken:       EncodePageToken(100),
			want: PageResult[int]{
				Items:         items[100:120],
				Start:         101,
				End:           120,
				Total:         120,
				NextPageToken: "",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Paginate(tc.items, tc.pageSize, tc.defaultPageSize, tc.maxPageSize, tc.pageToken)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Paginate() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Paginate() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestNormalizePageSize(t *testing.T) {
	testCases := []struct {
		name            string
		pageSize        int
		defaultPageSize int
		maxPageSize     int
		want            int
	}{
		{
			name:            "zero uses default",
			pageSize:        0,
			defaultPageSize: 50,
			maxPageSize:     500,
			want:            50,
		},
		{
			name:            "negative uses default",
			pageSize:        -1,
			defaultPageSize: 50,
			maxPageSize:     500,
			want:            50,
		},
		{
			name:            "valid size stays unchanged",
			pageSize:        25,
			defaultPageSize: 50,
			maxPageSize:     500,
			want:            25,
		},
		{
			name:            "oversized request is capped",
			pageSize:        800,
			defaultPageSize: 50,
			maxPageSize:     500,
			want:            500,
		},
		{
			name:            "default is also capped",
			pageSize:        0,
			defaultPageSize: 800,
			maxPageSize:     500,
			want:            500,
		},
		{
			name:            "zero maximum means no cap",
			pageSize:        800,
			defaultPageSize: 50,
			maxPageSize:     0,
			want:            800,
		},
		{
			name:            "negative maximum means no cap",
			pageSize:        800,
			defaultPageSize: 50,
			maxPageSize:     -1,
			want:            800,
		},
		{
			name:            "size equals maximum",
			pageSize:        500,
			defaultPageSize: 50,
			maxPageSize:     500,
			want:            500,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := NormalizePageSize(tc.pageSize, tc.defaultPageSize, tc.maxPageSize)
			if got != tc.want {
				t.Errorf("NormalizePageSize(%d, %d, %d) = %d, want %d",
					tc.pageSize, tc.defaultPageSize, tc.maxPageSize, got, tc.want)
			}
		})
	}
}

// TestFormatErrorAndErrorResult verifies markdown error formatting and MCP error result construction.
func TestFormatErrorAndErrorResult(t *testing.T) {
	testCases := []struct {
		name        string
		code        string
		bullets     []string
		wantMessage string
	}{
		{
			name:        "error code without bullets",
			code:        "NOT_FOUND",
			bullets:     nil,
			wantMessage: "Error: NOT_FOUND",
		},
		// Formats error code followed by a blank line and bullet list.
		{
			name:    "error code with bullets",
			code:    "INVALID_ARGUMENT",
			bullets: []string{"field foo is required", "must be positive"},
			wantMessage: `Error: INVALID_ARGUMENT

- field foo is required
- must be positive`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotFormatted := FormatError(tc.code, tc.bullets...)
			if diff := cmp.Diff(tc.wantMessage, gotFormatted); diff != "" {
				t.Errorf("FormatError() mismatch (-want +got):\n%s", diff)
			}

			ctx, rec := metadata.WithRecorder(context.Background())

			res, out, err := ErrorResult(ctx, tc.code, tc.bullets...)
			if err != nil {
				t.Fatalf("ErrorResult() returned error: %v", err)
			}
			if out != nil {
				t.Errorf("ErrorResult() out = %v, want nil", out)
			}
			wantRes := &mcp.CallToolResult{
				IsError: true,
				Content: []mcp.Content{&mcp.TextContent{Text: tc.wantMessage}},
			}
			if diff := cmp.Diff(wantRes, res, ignoreMCPUnexported); diff != "" {
				t.Errorf("ErrorResult() mismatch (-want +got):\n%s", diff)
			}
			if gotCode := rec.Snapshot().ErrorCode; gotCode != tc.code {
				t.Errorf("metadata ErrorCode = %q, want %q", gotCode, tc.code)
			}
		})
	}
}

type inspectionTestItem struct {
	ID     string
	Name   string
	Type   string
	Status string
	Start  time.Time
	End    time.Time
	Labels string
}

type inspectionTestData struct {
	Inspections []inspectionTestItem
}

func TestSet_InspectionsGolden(t *testing.T) {
	ts := MustParse(testdataFS, "testdata/inspections.md.tmpl")

	data := inspectionTestData{
		Inspections: []inspectionTestItem{
			{
				ID:     "2026-09-24-0130-a1b2",
				Name:   "prod-cluster-1 restart investigation",
				Type:   "Google Kubernetes Engine",
				Status: "DONE",
				Start:  time.Date(2026, time.September, 24, 1, 0, 0, 0, time.UTC),
				End:    time.Date(2026, time.September, 24, 2, 0, 0, 0, time.UTC),
				Labels: "projectId=my-gcp-project, clusterName=prod-cluster-1, location=us-central1",
			},
			{
				ID:     "2026-09-23-2210-c3d4",
				Name:   "staging upgrade check",
				Type:   "Google Kubernetes Engine",
				Status: "RUNNING",
				Start:  time.Date(2026, time.September, 23, 20, 0, 0, 0, time.UTC),
				End:    time.Date(2026, time.September, 23, 22, 0, 0, 0, time.UTC),
				Labels: "projectId=my-gcp-project, clusterName=staging-cluster",
			},
		},
	}

	got, err := ts.Render("inspections.md.tmpl", data)
	if err != nil {
		t.Fatalf("ts.Render() error: %v", err)
	}

	goldenBytes, err := testdataFS.ReadFile("testdata/inspections.golden.md")
	if err != nil {
		t.Fatalf("failed to read golden file: %v", err)
	}
	want := strings.TrimRight(string(goldenBytes), "\r\n")

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Render(inspections.md.tmpl) mismatch (-want +got):\n%s", diff)
	}

	toolResult, extra, err := ts.ToolResult("inspections.md.tmpl", data)
	if err != nil {
		t.Fatalf("ts.ToolResult() error: %v", err)
	}
	if extra != nil {
		t.Errorf("extra = %v, want nil", extra)
	}
	wantToolResult := &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: want}},
	}
	if diff := cmp.Diff(wantToolResult, toolResult, ignoreMCPUnexported); diff != "" {
		t.Errorf("ToolResult() mismatch (-want +got):\n%s", diff)
	}

	errCtx, errRec := metadata.WithRecorder(context.Background())
	errToolResult, errExtra, err := ts.ErrorToolResult(errCtx, "TEST_ERROR_CODE", "inspections.md.tmpl", data)
	if err != nil {
		t.Fatalf("ts.ErrorToolResult() error: %v", err)
	}
	if errExtra != nil {
		t.Errorf("errExtra = %v, want nil", errExtra)
	}
	wantErrToolResult := &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: want}},
	}
	if diff := cmp.Diff(wantErrToolResult, errToolResult, ignoreMCPUnexported); diff != "" {
		t.Errorf("ErrorToolResult() mismatch (-want +got):\n%s", diff)
	}
	if gotCode := errRec.Snapshot().ErrorCode; gotCode != "TEST_ERROR_CODE" {
		t.Errorf("metadata ErrorCode = %q, want %q", gotCode, "TEST_ERROR_CODE")
	}

	resResult, err := ts.ResourceResult("khi://inspections", "inspections.md.tmpl", data)
	if err != nil {
		t.Fatalf("ts.ResourceResult() error: %v", err)
	}
	wantResResult := &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      "khi://inspections",
				MIMEType: "text/markdown",
				Text:     want,
			},
		},
	}
	if diff := cmp.Diff(wantResResult, resResult, ignoreMCPUnexported); diff != "" {
		t.Errorf("ResourceResult() mismatch (-want +got):\n%s", diff)
	}
}

// TestFormatCELErrorAndCELErrorResult verifies CEL validation error formatting and MCP error result construction.
func TestFormatCELErrorAndCELErrorResult(t *testing.T) {
	wantMessage := strings.Join([]string{
		"Error: INVALID_CEL",
		"",
		"- Field: `filter.timelineQuery`",
		"- Expression: `path.kind`",
		"- Message: expression must evaluate to bool, got string",
	}, "\n")

	gotFormatted := FormatCELError("filter.timelineQuery", "path.kind", errors.New("expression must evaluate to bool, got string"))
	if diff := cmp.Diff(wantMessage, gotFormatted); diff != "" {
		t.Errorf("FormatCELError() mismatch (-want +got):\n%s", diff)
	}

	ctx, rec := metadata.WithRecorder(context.Background())

	res, out, err := CELErrorResult(ctx, "filter.timelineQuery", "path.kind", errors.New("expression must evaluate to bool, got string"))
	if err != nil {
		t.Fatalf("CELErrorResult() returned error: %v", err)
	}
	if out != nil {
		t.Errorf("CELErrorResult() out = %v, want nil", out)
	}
	wantRes := &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: wantMessage}},
	}
	if diff := cmp.Diff(wantRes, res, ignoreMCPUnexported); diff != "" {
		t.Errorf("CELErrorResult() mismatch (-want +got):\n%s", diff)
	}
	if gotCode := rec.Snapshot().ErrorCode; gotCode != "INVALID_CEL" {
		t.Errorf("metadata ErrorCode = %q, want %q", gotCode, "INVALID_CEL")
	}
}

// TestDecodePageToken verifies page token decoding for empty, valid, and malformed tokens.
func TestDecodePageToken(t *testing.T) {
	testCases := []struct {
		name          string
		token         string
		wantOffset    int
		wantErrSubstr string
	}{
		// Empty page token defaults to offset 0 without error.
		{
			name:       "empty token returns zero offset",
			token:      "",
			wantOffset: 0,
		},
		// Encoded zero offset round-trips to offset 0 without error.
		{
			name:       "zero offset token round-trips",
			token:      EncodePageToken(0),
			wantOffset: 0,
		},
		// Encoded positive offset round-trips to the same integer offset.
		{
			name:       "positive offset token round-trips",
			token:      EncodePageToken(42),
			wantOffset: 42,
		},
		// Invalid base64url encoding returns an encoding error.
		{
			name:          "invalid base64url returns error",
			token:         "!!!",
			wantErrSubstr: "invalid page token encoding",
		},
		// Valid base64url encoding with malformed JSON returns a payload error.
		{
			name:          "valid base64url with invalid JSON returns error",
			token:         base64.RawURLEncoding.EncodeToString([]byte("{")),
			wantErrSubstr: "invalid page token payload",
		},
		// Negative offset inside a valid JSON token returns a negative offset error.
		{
			name:          "negative offset returns error",
			token:         EncodePageToken(-5),
			wantErrSubstr: "invalid negative page token offset",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodePageToken(tc.token)

			if tc.wantErrSubstr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrSubstr) {
					t.Fatalf("DecodePageToken(%q) error = %v, want substring %q", tc.token, err, tc.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodePageToken(%q) unexpected error: %v", tc.token, err)
			}
			if got != tc.wantOffset {
				t.Errorf("DecodePageToken(%q) = %d, want %d", tc.token, got, tc.wantOffset)
			}
		})
	}
}

// TestParse verifies template parsing, extra function overrides, and wrapped parse errors.
func TestParse(t *testing.T) {
	testCases := []struct {
		name          string
		fsys          fs.FS
		pattern       string
		extraFuncs    []template.FuncMap
		templateName  string
		data          any
		wantRendered  string
		wantErrSubstr string
	}{
		// Applies custom extraFuncs and overrides a default function when rendering.
		{
			name: "applies extraFuncs and overrides default function",
			fsys: fstest.MapFS{
				"custom.md.tmpl": {Data: []byte("{{greet .}} {{percent 0.5}}")},
			},
			pattern: "*.md.tmpl",
			extraFuncs: []template.FuncMap{
				{
					"greet":   func(name string) string { return "hi " + name },
					"percent": func(ratio float64) string { return "override" },
				},
			},
			templateName: "custom.md.tmpl",
			data:         "world",
			wantRendered: "hi world override",
		},
		// Returns a wrapped error mentioning the pattern when no files match.
		{
			name:          "unmatched pattern returns wrapped error",
			fsys:          testdataFS,
			pattern:       "testdata/*.missing",
			wantErrSubstr: `failed to parse markdown templates "testdata/*.missing"`,
		},
		// Returns a wrapped error when template syntax is invalid.
		{
			name: "invalid template syntax returns wrapped error",
			fsys: fstest.MapFS{
				"broken.md.tmpl": {Data: []byte("{{if .}}")},
			},
			pattern:       "*.md.tmpl",
			wantErrSubstr: `failed to parse markdown templates "*.md.tmpl"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			set, err := Parse(tc.fsys, tc.pattern, tc.extraFuncs...)

			if tc.wantErrSubstr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrSubstr) {
					t.Fatalf("Parse() error = %v, want substring %q", err, tc.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}
			got, err := set.Render(tc.templateName, tc.data)
			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if got != tc.wantRendered {
				t.Errorf("Render() = %q, want %q", got, tc.wantRendered)
			}
		})
	}
}

// TestMustParse_PanicsOnError verifies that MustParse panics when template parsing fails.
func TestMustParse_PanicsOnError(t *testing.T) {
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		MustParse(testdataFS, "testdata/*.missing")
	}()

	if recovered == nil {
		t.Fatal("MustParse() did not panic on unmatched pattern")
	}
}

// TestSet_MissingTemplateErrors verifies that rendering a missing template returns a wrapped error across all result helpers.
func TestSet_MissingTemplateErrors(t *testing.T) {
	ts := MustParse(testdataFS, "testdata/*.md.tmpl")

	testCases := []struct {
		name string
		call func() (bool, error)
	}{
		// Returns a wrapped error and empty string from Render when the template is missing.
		{
			name: "Render",
			call: func() (bool, error) {
				text, err := ts.Render("missing.md.tmpl", nil)
				return text == "", err
			},
		},
		// Returns a wrapped error and nil results from ToolResult when the template is missing.
		{
			name: "ToolResult",
			call: func() (bool, error) {
				res, extra, err := ts.ToolResult("missing.md.tmpl", nil)
				return res == nil && extra == nil, err
			},
		},
		// Returns a wrapped error and nil results from ErrorToolResult without recording an error code when the template is missing.
		{
			name: "ErrorToolResult",
			call: func() (bool, error) {
				ctx, rec := metadata.WithRecorder(context.Background())
				res, extra, err := ts.ErrorToolResult(ctx, "MISSING_TEMPLATE_CODE", "missing.md.tmpl", nil)
				return res == nil && extra == nil && rec.Snapshot().ErrorCode == "", err
			},
		},
		// Returns a wrapped error and nil ReadResourceResult from ResourceResult when the template is missing.
		{
			name: "ResourceResult",
			call: func() (bool, error) {
				res, err := ts.ResourceResult("khi://missing", "missing.md.tmpl", nil)
				return res == nil, err
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotZero, err := tc.call()

			wantErrSubstr := `failed to render markdown template "missing.md.tmpl"`
			if err == nil || !strings.Contains(err.Error(), wantErrSubstr) {
				t.Fatalf("%s error = %v, want substring %q", tc.name, err, wantErrSubstr)
			}
			if errors.Unwrap(err) == nil {
				t.Errorf("%s error = %v, want wrapped error", tc.name, err)
			}
			if !gotZero {
				t.Errorf("%s returned non-empty or non-nil result on error", tc.name)
			}
		})
	}
}

// TestSet_RenderPaginatedLogs verifies rendering of paginated_logs.md.tmpl with and without a nextPageToken.
func TestSet_RenderPaginatedLogs(t *testing.T) {
	ts := MustParse(testdataFS, "testdata/*.md.tmpl")

	testCases := []struct {
		name string
		data PageResult[string]
		want string
	}{
		// Renders log items and pagination footer when NextPageToken is non-empty.
		{
			name: "with next page token",
			data: PageResult[string]{
				Items:         []string{"log-1", "log-2"},
				Start:         1,
				End:           2,
				Total:         5,
				NextPageToken: "tok123",
			},
			want: strings.Join([]string{
				"# Logs (1-2 of 5)",
				"",
				"- log-1",
				"- log-2",
				"",
				`pageToken: "tok123"`,
			}, "\n"),
		},
		// Omits the pagination footer when NextPageToken is empty on the final page.
		{
			name: "without next page token",
			data: PageResult[string]{
				Items:         []string{"log-3", "log-4"},
				Start:         3,
				End:           4,
				Total:         4,
				NextPageToken: "",
			},
			want: strings.Join([]string{
				"# Logs (3-4 of 4)",
				"",
				"- log-3",
				"- log-4",
			}, "\n"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ts.Render("paginated_logs.md.tmpl", tc.data)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Render(paginated_logs.md.tmpl) mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
