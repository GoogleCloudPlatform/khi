// Copyright 2025 Google LLC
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

package errorreport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"cloud.google.com/go/errorreporting"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/api/option"

	"github.com/GoogleCloudPlatform/khi/pkg/common/constants"
)

type testContextKey struct{}

type metadataEntry struct {
	key   string
	value string
}

type recordedReport struct {
	ctx context.Context
	err error
}

type recordingReportWriter struct {
	reports []recordedReport
}

func (w *recordingReportWriter) WriteReportSync(ctx context.Context, err error) {
	w.reports = append(w.reports, recordedReport{ctx: ctx, err: err})
}

type capturedLogRecord struct {
	ctx     context.Context
	level   slog.Level
	message string
	attrs   map[string]string
}

type capturingSlogHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *capturingSlogHandler) Enabled(context.Context, slog.Level) bool {
	return true
}

func (h *capturingSlogHandler) Handle(ctx context.Context, record slog.Record) error {
	attrs := map[string]string{}
	record.Attrs(func(attr slog.Attr) bool {
		attrs[attr.Key] = attr.Value.String()
		return true
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, capturedLogRecord{
		ctx:     ctx,
		level:   record.Level,
		message: record.Message,
		attrs:   attrs,
	})
	return nil
}

func (h *capturingSlogHandler) WithAttrs([]slog.Attr) slog.Handler {
	return h
}

func (h *capturingSlogHandler) WithGroup(string) slog.Handler {
	return h
}

func (h *capturingSlogHandler) snapshot() []capturedLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.records)
}

func installCapturingSlogHandler(t *testing.T) *capturingSlogHandler {
	t.Helper()
	previous := slog.Default()
	handler := &capturingSlogHandler{}
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() {
		slog.SetDefault(previous)
	})
	return handler
}

type recordedCloudEntry struct {
	ctx   context.Context
	entry errorreporting.Entry
}

type fakeCloudErrorReportingClient struct {
	reportErr error
	entries   []recordedCloudEntry
}

func (f *fakeCloudErrorReportingClient) ReportSync(ctx context.Context, entry errorreporting.Entry) error {
	f.entries = append(f.entries, recordedCloudEntry{ctx: ctx, entry: entry})
	return f.reportErr
}

func (f *fakeCloudErrorReportingClient) Close() error {
	return nil
}

// TestCloudErrorReportWriterKeepWorkingWhenReporterFailsToWrite verifies WriteReportSync does not panic and logs an error when the Cloud Error Reporting client fails.
func TestCloudErrorReportWriterKeepWorkingWhenReporterFailsToWrite(t *testing.T) {
	handler := installCapturingSlogHandler(t)
	reporter, err := NewCloudErrorReportWriter("kubernetes-history-inspector", "An invalid api key")
	if err != nil {
		t.Fatalf("NewCloudErrorReportWriter() unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := reporter.client.Close(); closeErr != nil {
			t.Errorf("reporter.client.Close() unexpected error: %v", closeErr)
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	reporter.WriteReportSync(ctx, errors.New("a test value"))

	records := handler.snapshot()
	if len(records) != 1 {
		t.Fatalf("len(records) = %d, want 1", len(records))
	}
	if records[0].level != slog.LevelError {
		t.Errorf("records[0].level = %v, want %v", records[0].level, slog.LevelError)
	}
}

// TestReporterMetadata verifies SetMetadataEntry and GetMetadata store and return metadata entries accurately.
func TestReporterMetadata(t *testing.T) {
	testCases := []struct {
		name    string
		entries []metadataEntry
		want    map[string]string
	}{
		// Returns an empty map when no metadata entries have been set.
		{
			name:    "no metadata",
			entries: nil,
			want:    map[string]string{},
		},
		// Returns all distinct metadata entries that were set on the reporter.
		{
			name: "with metadata",
			entries: []metadataEntry{
				{key: "key1", value: "value1"},
				{key: "key2", value: "value2"},
			},
			want: map[string]string{
				"key1": "value1",
				"key2": "value2",
			},
		},
		// Overwrites an existing key with the most recently set value.
		{
			name: "overwrite existing key",
			entries: []metadataEntry{
				{key: "key1", value: "initial"},
				{key: "key1", value: "updated"},
			},
			want: map[string]string{
				"key1": "updated",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reporter := NewReporter(nil)
			for _, entry := range tc.entries {
				reporter.SetMetadataEntry(entry.key, entry.value)
			}

			got := reporter.GetMetadata()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GetMetadata() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestReporterGetMetadataReturnsCopy verifies mutating the map returned by GetMetadata does not mutate reporter state.
func TestReporterGetMetadataReturnsCopy(t *testing.T) {
	reporter := NewReporter(nil)
	reporter.SetMetadataEntry("key1", "value1")
	snapshot := reporter.GetMetadata()

	snapshot["key1"] = "mutated"
	snapshot["extra"] = "injected"

	got := reporter.GetMetadata()
	want := map[string]string{"key1": "value1"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("GetMetadata() mismatch (-want +got):\n%s", diff)
	}
}

// TestReporterMetadataConcurrentAccess verifies SetMetadataEntry and GetMetadata remain race-free under concurrent writers and readers.
func TestReporterMetadataConcurrentAccess(t *testing.T) {
	writers, iterations := 8, 200
	if testing.Short() {
		writers, iterations = 4, 20
	}
	reporter := NewReporter(nil)
	var waitGroup sync.WaitGroup
	var sawNil atomic.Bool

	for writerIndex := range writers {
		waitGroup.Add(2)
		go func(id int) {
			defer waitGroup.Done()
			key := fmt.Sprintf("key-%d", id)
			for iter := range iterations {
				reporter.SetMetadataEntry(key, fmt.Sprintf("value-%d", iter))
			}
		}(writerIndex)
		go func() {
			defer waitGroup.Done()
			for range iterations {
				if reporter.GetMetadata() == nil {
					sawNil.Store(true)
				}
			}
		}()
	}
	waitGroup.Wait()

	if sawNil.Load() {
		t.Errorf("GetMetadata() returned nil during concurrent access")
	}
	got := reporter.GetMetadata()
	if len(got) != writers {
		t.Errorf("len(GetMetadata()) = %d, want %d", len(got), writers)
	}
}

// TestGetErrorMessageWithMetadata verifies getErrorMessageWithMetadata appends sorted metadata only when metadata is non-empty.
func TestGetErrorMessageWithMetadata(t *testing.T) {
	testCases := []struct {
		name          string
		inputErr      error
		inputMetadata map[string]string
		want          string
	}{
		// Returns the original error message unchanged when metadata is empty.
		{
			name:          "no metadata",
			inputErr:      errors.New("test error"),
			inputMetadata: map[string]string{},
			want:          "test error",
		},
		// Appends sorted metadata bullet points when metadata is present.
		{
			name:     "with metadata",
			inputErr: errors.New("test error"),
			inputMetadata: map[string]string{
				"key1": "value1",
				"key2": "value2",
			},
			want: `test error
  Metadata:
    * key1: value1
    * key2: value2
`,
		},
		// Sorts metadata keys lexicographically regardless of map insertion order.
		{
			name:     "unsorted keys",
			inputErr: errors.New("test error"),
			inputMetadata: map[string]string{
				"zeta":  "last",
				"alpha": "first",
				"mid":   "middle",
			},
			want: `test error
  Metadata:
    * alpha: first
    * mid: middle
    * zeta: last
`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reporter := &Reporter{
				metadata: tc.inputMetadata,
			}

			got := reporter.getErrorMessageWithMetadata(tc.inputErr)

			if diff := cmp.Diff(tc.want, got.Error()); diff != "" {
				t.Errorf("getErrorMessageWithMetadata() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestReporterReportSync verifies ReportSync propagates the caller context and formats errors with metadata before delegating to ReportWriter.
func TestReporterReportSync(t *testing.T) {
	testCases := []struct {
		name     string
		entries  []metadataEntry
		inputErr error
		traceVal string
		wantMsg  string
	}{
		// Delegates the original error message and caller context when metadata is empty.
		{
			name:     "without metadata",
			inputErr: errors.New("sync failure"),
			traceVal: "trace-plain",
			wantMsg:  "sync failure",
		},
		// Delegates the metadata-annotated error message and caller context when metadata is set.
		{
			name: "with metadata",
			entries: []metadataEntry{
				{key: "cluster", value: "gke-prod"},
			},
			inputErr: errors.New("sync failure"),
			traceVal: "trace-meta",
			wantMsg: `sync failure
  Metadata:
    * cluster: gke-prod
`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			writer := &recordingReportWriter{}
			reporter := NewReporter(writer)
			for _, entry := range tc.entries {
				reporter.SetMetadataEntry(entry.key, entry.value)
			}
			ctx := context.WithValue(t.Context(), testContextKey{}, tc.traceVal)

			reporter.ReportSync(ctx, tc.inputErr)

			if len(writer.reports) != 1 {
				t.Fatalf("len(writer.reports) = %d, want 1", len(writer.reports))
			}
			if gotTrace := writer.reports[0].ctx.Value(testContextKey{}); gotTrace != tc.traceVal {
				t.Errorf("writer.reports[0].ctx value = %v, want %q", gotTrace, tc.traceVal)
			}
			if diff := cmp.Diff(tc.wantMsg, writer.reports[0].err.Error()); diff != "" {
				t.Errorf("ReportSync() error mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestConsoleReportWriterWriteReportSync verifies WriteReportSync logs the error at error level with the caller context.
func TestConsoleReportWriterWriteReportSync(t *testing.T) {
	handler := installCapturingSlogHandler(t)
	writer := &ConsoleReportWriter{}
	ctx := context.WithValue(t.Context(), testContextKey{}, "console-trace")

	writer.WriteReportSync(ctx, errors.New("console boom"))

	records := handler.snapshot()
	if len(records) != 1 {
		t.Fatalf("len(records) = %d, want 1", len(records))
	}
	if records[0].level != slog.LevelError {
		t.Errorf("records[0].level = %v, want %v", records[0].level, slog.LevelError)
	}
	if records[0].message != "console boom" {
		t.Errorf("records[0].message = %q, want %q", records[0].message, "console boom")
	}
	if gotTrace := records[0].ctx.Value(testContextKey{}); gotTrace != "console-trace" {
		t.Errorf("records[0].ctx value = %v, want %q", gotTrace, "console-trace")
	}
}

type cloudClientFactoryCall struct {
	ProjectID string
	Config    errorreporting.Config
	OptCount  int
}

// TestNewCloudErrorReportWriterWith verifies client factory configuration forwarding and error wrapping.
func TestNewCloudErrorReportWriterWith(t *testing.T) {
	factoryErr := errors.New("dial refused")

	testCases := []struct {
		name       string
		projectID  string
		apiKey     string
		factoryErr error
		wantCall   cloudClientFactoryCall
		wantErr    error
		wantWriter bool
	}{
		// Forwards project ID and service metadata to the client factory and returns a writer on success.
		{
			name:      "valid client creation",
			projectID: "demo-project",
			apiKey:    "demo-key",
			wantCall: cloudClientFactoryCall{
				ProjectID: "demo-project",
				Config: errorreporting.Config{
					ServiceName:    "kubernetes-history-inspector",
					ServiceVersion: constants.VERSION,
				},
				OptCount: 1,
			},
			wantWriter: true,
		},
		// Wraps and returns the client factory error when client initialization fails.
		{
			name:       "client factory error",
			projectID:  "demo-project",
			apiKey:     "bad-key",
			factoryErr: factoryErr,
			wantCall: cloudClientFactoryCall{
				ProjectID: "demo-project",
				Config: errorreporting.Config{
					ServiceName:    "kubernetes-history-inspector",
					ServiceVersion: constants.VERSION,
				},
				OptCount: 1,
			},
			wantErr:    factoryErr,
			wantWriter: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var gotCall cloudClientFactoryCall
			fakeClient := &fakeCloudErrorReportingClient{}

			gotWriter, err := newCloudErrorReportWriterWith(cloudErrorReportWriterParams{
				projectID: tc.projectID,
				apiKey:    tc.apiKey,
				newClient: func(_ context.Context, projectID string, cfg errorreporting.Config, opts ...option.ClientOption) (cloudErrorReportingClient, error) {
					gotCall = cloudClientFactoryCall{
						ProjectID: projectID,
						Config:    cfg,
						OptCount:  len(opts),
					}
					return fakeClient, tc.factoryErr
				},
			})

			if diff := cmp.Diff(tc.wantCall, gotCall); diff != "" {
				t.Errorf("client factory call mismatch (-want +got):\n%s", diff)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("newCloudErrorReportWriterWith() error = %v, want errors.Is(%v)", err, tc.wantErr)
			}
			if (gotWriter != nil) != tc.wantWriter {
				t.Errorf("gotWriter != nil is %v, want %v (gotWriter=%v)", gotWriter != nil, tc.wantWriter, gotWriter)
			}
			if tc.wantWriter && gotWriter != nil && gotWriter.client != fakeClient {
				t.Errorf("gotWriter.client = %v, want fakeClient", gotWriter.client)
			}
		})
	}
}

// TestCloudErrorReportWriterWriteReportSync verifies WriteReportSync sends entries with caller context and logs client errors without panicking.
func TestCloudErrorReportWriterWriteReportSync(t *testing.T) {
	testCases := []struct {
		name         string
		clientErr    error
		wantLogCount int
		wantErrAttr  string
	}{
		// Emits no error logs when the Cloud Error Reporting client succeeds.
		{
			name:         "client succeeds",
			wantLogCount: 0,
		},
		// Logs a structured error record containing the underlying client error when reporting fails.
		{
			name:         "client returns error",
			clientErr:    errors.New("rpc unavailable"),
			wantLogCount: 1,
			wantErrAttr:  "rpc unavailable",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			handler := installCapturingSlogHandler(t)
			fakeClient := &fakeCloudErrorReportingClient{reportErr: tc.clientErr}
			writer := &CloudErrorReportWriter{client: fakeClient}
			ctx := context.WithValue(t.Context(), testContextKey{}, "cloud-trace")
			inputErr := errors.New("reported failure")

			writer.WriteReportSync(ctx, inputErr)

			if len(fakeClient.entries) != 1 {
				t.Fatalf("len(fakeClient.entries) = %d, want 1", len(fakeClient.entries))
			}
			if gotTrace := fakeClient.entries[0].ctx.Value(testContextKey{}); gotTrace != "cloud-trace" {
				t.Errorf("entry ctx value = %v, want %q", gotTrace, "cloud-trace")
			}
			if !errors.Is(fakeClient.entries[0].entry.Error, inputErr) {
				t.Errorf("entry.Error = %v, want %v", fakeClient.entries[0].entry.Error, inputErr)
			}
			records := handler.snapshot()
			if len(records) != tc.wantLogCount {
				t.Fatalf("len(records) = %d, want %d", len(records), tc.wantLogCount)
			}
			if tc.wantLogCount > 0 {
				if records[0].level != slog.LevelError {
					t.Errorf("records[0].level = %v, want %v", records[0].level, slog.LevelError)
				}
				if records[0].attrs["error"] != tc.wantErrAttr {
					t.Errorf("records[0].attrs[error] = %q, want %q", records[0].attrs["error"], tc.wantErrAttr)
				}
			}
		})
	}
}
