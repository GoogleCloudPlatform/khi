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

package report

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type testLogSpec struct {
	summary  string
	yamlBody string
	at       time.Time
	severity *khifilev6.Severity
}

type loadCall struct {
	inspectionID string
	logIDs       []uint32
}

type recordingLogLoader struct {
	delegate        LogLoader
	calls           []loadCall
	errByInspection map[string]error
}

type stubEmbedder struct {
	embedType  string
	validateFn func(ctx context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic
	renderFn   func(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error)
}

// TestRegistry_RegisterAndLookup verifies valid embedder registration and duplicate rejection.
func TestRegistry_RegisterAndLookup(t *testing.T) {
	testCases := []struct {
		name        string
		embedTypes  []string
		wantErrPart string
		wantTypes   []string
	}{
		// Registers distinct valid snake_case types and sorts List output ascending by type name.
		{
			name: "registers valid embedders sorted by type",
			embedTypes: []string{
				"zeta_item",
				"alpha_1",
			},
			wantTypes: []string{
				"alpha_1",
				"zeta_item",
			},
		},
		// Rejects a second embedder sharing an already registered type name.
		{
			name: "rejects duplicate type",
			embedTypes: []string{
				"custom",
				"custom",
			},
			wantErrPart: "duplicate",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewRegistry()

			var regErr error
			for _, typ := range tc.embedTypes {
				if err := reg.Register(&stubEmbedder{
					embedType: typ,
				}); err != nil {
					regErr = err
					break
				}
			}

			if tc.wantErrPart != "" {
				if regErr == nil || !strings.Contains(regErr.Error(), tc.wantErrPart) {
					t.Fatalf("Register() err = %v, want substring %q", regErr, tc.wantErrPart)
				}
				return
			}
			if regErr != nil {
				t.Fatalf("Register() unexpected error: %v", regErr)
			}
			gotSpecs := reg.List()
			gotTypes := make([]string, len(gotSpecs))
			for i, spec := range gotSpecs {
				gotTypes[i] = spec.Type
			}
			if diff := cmp.Diff(tc.wantTypes, gotTypes); diff != "" {
				t.Errorf("List() types mismatch (-want +got):\n%s", diff)
			}
			if _, ok := reg.Lookup(tc.wantTypes[0]); !ok {
				t.Errorf("Lookup(%q) = false, want true", tc.wantTypes[0])
			}
			if _, ok := reg.Lookup("missing"); ok {
				t.Errorf("Lookup(\"missing\") = true, want false")
			}
		})
	}
}

// TestNewDefaultRegistry verifies all built-in embedders are registered in sorted order with valid non-empty specs.
func TestNewDefaultRegistry(t *testing.T) {
	reg := NewDefaultRegistry()

	specs := reg.List()

	gotTypes := make([]string, len(specs))
	for i, spec := range specs {
		gotTypes[i] = spec.Type
		if spec.Summary == "" {
			t.Errorf("spec %q has empty summary", spec.Type)
		}
		if spec.Example == "" {
			t.Errorf("spec %q has empty example", spec.Type)
		}
		if spec.ArgsSchema == nil || len(spec.ArgsSchema.Properties) == 0 {
			t.Errorf("spec %q has empty args schema", spec.Type)
		}
	}
	wantTypes := []string{
		"log",
		"log_query",
		"timeline_evidence",
	}
	if diff := cmp.Diff(wantTypes, gotTypes); diff != "" {
		t.Errorf("default registry types mismatch (-want +got):\n%s", diff)
	}
}

// TestMustArgsSchema verifies MustArgsSchema derives JSON Schema metadata from json and jsonschema tags.
func TestMustArgsSchema(t *testing.T) {
	type sampleArgs struct {
		ID    string `json:"id" jsonschema:"Required identifier."`
		Limit *int   `json:"limit,omitempty" jsonschema:"Optional limit."`
	}
	type schemaSummary struct {
		schemaType string
		required   []string
		idType     string
		idDesc     string
		limitDesc  string
	}

	schema := MustArgsSchema[sampleArgs]()

	got := schemaSummary{
		schemaType: schema.Type,
		required:   schema.Required,
		idType:     schema.Properties["id"].Type,
		idDesc:     schema.Properties["id"].Description,
		limitDesc:  schema.Properties["limit"].Description,
	}
	want := schemaSummary{
		schemaType: "object",
		required:   []string{"id"},
		idType:     "string",
		idDesc:     "Required identifier.",
		limitDesc:  "Optional limit.",
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(schemaSummary{})); diff != "" {
		t.Errorf("MustArgsSchema() mismatch (-want +got):\n%s", diff)
	}
}

// TestMustArgsSchema_UnsupportedTypePanics verifies MustArgsSchema panics on types that cannot produce a JSON Schema.
func TestMustArgsSchema_UnsupportedTypePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Errorf("MustArgsSchema[chan int]() did not panic")
		}
	}()

	got := MustArgsSchema[chan int]()
	t.Errorf("MustArgsSchema[chan int]() = %+v, want panic", got)
}

func (l *recordingLogLoader) LoadLogs(ctx context.Context, inspectionID string, logIDs *roaring.Bitmap) (*workbench.LogSource, error) {
	l.calls = append(l.calls, loadCall{
		inspectionID: inspectionID,
		logIDs:       logIDs.ToArray(),
	})
	if err, ok := l.errByInspection[inspectionID]; ok {
		return nil, err
	}
	return l.delegate.LoadLogs(ctx, inspectionID, logIDs)
}

func (s *stubEmbedder) Type() string {
	return s.embedType
}

func (s *stubEmbedder) Describe() EmbedderSpec {
	return EmbedderSpec{
		Type:    s.embedType,
		Summary: "stub embedder",
		Example: "example",
	}
}

func (s *stubEmbedder) Validate(ctx context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
	if s.validateFn != nil {
		return s.validateFn(ctx, ectx, req)
	}
	return nil
}

func (s *stubEmbedder) Render(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
	if s.renderFn != nil {
		return s.renderFn(ctx, ectx, req)
	}
	return "rendered", nil
}

func newTestLogLoader(t *testing.T, archives map[string][]testLogSpec) *recordingLogLoader {
	t.Helper()
	srv, err := coreinspection.NewServer(nil)
	if err != nil {
		t.Fatalf("coreinspection.NewServer() unexpected error: %v", err)
	}
	for inspectionID, specs := range archives {
		registerTestArchive(t, srv, inspectionID, specs)
	}
	indexMgr := workbench.NewInspectionIndexManager(srv, t.TempDir())
	t.Cleanup(indexMgr.Wait)
	mgr := workbench.NewWorkbenchManager(srv, indexMgr, 64*1024*1024)
	return &recordingLogLoader{
		delegate:        mgr,
		errByInspection: make(map[string]error),
	}
}

func registerTestArchive(t *testing.T, srv *coreinspection.InspectionTaskServer, inspectionID string, specs []testLogSpec) {
	t.Helper()
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	for _, spec := range specs {
		bodyNode, parseErr := structured.FromYAML(spec.yamlBody)
		if parseErr != nil {
			t.Fatalf("structured.FromYAML() unexpected error: %v", parseErr)
		}
		at := spec.at
		if at.IsZero() {
			at = time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
		}
		sev := spec.severity
		if sev == nil {
			sev = inspectioncore.SeverityInfo
		}
		entry := log.NewLogWithTimestamp(gen, structured.NewNodeReader(bodyNode), at)
		if addErr := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
			Log:       entry,
			Summary:   spec.summary,
			Timestamp: at,
			Severity:  sev,
			LogType:   k8saudit.LogTypeAudit,
		}); addErr != nil {
			t.Fatalf("AddLog() unexpected error: %v", addErr)
		}
	}
	if err := builder.Build(context.Background()); err != nil {
		t.Fatalf("builder.Build() unexpected error: %v", err)
	}
	archivePath := filepath.Join(t.TempDir(), inspectionID+".khi")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatalf("os.WriteFile() unexpected error: %v", err)
	}
	repo := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)
	srv.RegisterImportedInspection(inspectionID, repo, typedmap.NewTypedMap().AsReadonly())
}

func issueTestScene(t *testing.T, store *scene.Store, inspectionID string, overlay *scene.Overlay) scene.Stored {
	t.Helper()
	stored, err := store.Issue("", scene.Spec{
		InspectionID: inspectionID,
	}, scene.Document{
		InspectionID: inspectionID,
		Overlay:      overlay,
	})
	if err != nil {
		t.Fatalf("store.Issue() unexpected error: %v", err)
	}
	return stored
}
