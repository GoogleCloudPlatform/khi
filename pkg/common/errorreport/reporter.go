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
	"maps"
	"slices"
	"strings"
	"sync"

	"cloud.google.com/go/errorreporting"
	"google.golang.org/api/option"

	"github.com/GoogleCloudPlatform/khi/pkg/common/constants"
)

// DefaultErrorReporter is the default reporter used to report errors on panic.
var DefaultErrorReporter *Reporter = &Reporter{
	metadata: map[string]string{},
	writer:   &ConsoleReportWriter{},
}

var (
	_ ReportWriter = &ConsoleReportWriter{}
	_ ReportWriter = &CloudErrorReportWriter{}
)

// Reporter records errors with attached metadata using a ReportWriter.
type Reporter struct {
	metadata     map[string]string
	metadataLock sync.RWMutex
	writer       ReportWriter
}

// ReportWriter writes error reports synchronously to a destination such as structured logs or an error-reporting backend.
type ReportWriter interface {
	// WriteReportSync reports the given error synchronously.
	WriteReportSync(ctx context.Context, err error)
}

// ConsoleReportWriter writes error reports using slog.ErrorContext.
type ConsoleReportWriter struct {
}

// CloudErrorReportWriter sends error reports to Google Cloud Error Reporting.
type CloudErrorReportWriter struct {
	client cloudErrorReportingClient
}

type cloudErrorReportingClient interface {
	ReportSync(ctx context.Context, e errorreporting.Entry) error
	Close() error
}

type cloudErrorReportWriterParams struct {
	projectID string
	apiKey    string
	newClient func(ctx context.Context, projectID string, cfg errorreporting.Config, opts ...option.ClientOption) (cloudErrorReportingClient, error)
}

// NewReporter returns a new Reporter with the given ReportWriter.
func NewReporter(reportWriter ReportWriter) *Reporter {
	return &Reporter{
		metadata: map[string]string{},
		writer:   reportWriter,
	}
}

// GetMetadata returns a copy of the current metadata map.
func (r *Reporter) GetMetadata() map[string]string {
	r.metadataLock.RLock()
	defer r.metadataLock.RUnlock()
	return maps.Clone(r.metadata)
}

// SetMetadataEntry sets a metadata key-value pair included in subsequent error reports.
func (r *Reporter) SetMetadataEntry(key string, value string) {
	r.metadataLock.Lock()
	defer r.metadataLock.Unlock()
	r.metadata[key] = value
}

// ReportSync reports the error using the report writer.
func (r *Reporter) ReportSync(ctx context.Context, err error) {
	r.writer.WriteReportSync(ctx, r.getErrorMessageWithMetadata(err))
}

func (r *Reporter) getErrorMessageWithMetadata(err error) error {
	metadata := r.GetMetadata()
	message := err.Error()
	if len(metadata) > 0 {
		// Sort keys so the formatted metadata block is deterministic across runs.
		sortedKeys := slices.Sorted(maps.Keys(metadata))
		var builder strings.Builder
		for _, key := range sortedKeys {
			fmt.Fprintf(&builder, "    * %s: %s\n", key, metadata[key])
		}
		message = fmt.Sprintf("%s\n  Metadata:\n%s", message, builder.String())
	}
	return errors.New(message)
}

// WriteReportSync logs the error using slog.ErrorContext.
func (r *ConsoleReportWriter) WriteReportSync(ctx context.Context, err error) {
	slog.ErrorContext(ctx, err.Error())
}

// NewCloudErrorReportWriter returns a new instance of CloudErrorReportWriter.
func NewCloudErrorReportWriter(projectId string, apiKey string) (*CloudErrorReportWriter, error) {
	return newCloudErrorReportWriterWith(cloudErrorReportWriterParams{
		projectID: projectId,
		apiKey:    apiKey,
		newClient: func(ctx context.Context, projectID string, cfg errorreporting.Config, opts ...option.ClientOption) (cloudErrorReportingClient, error) {
			return errorreporting.NewClient(ctx, projectID, cfg, opts...)
		},
	})
}

func newCloudErrorReportWriterWith(params cloudErrorReportWriterParams) (*CloudErrorReportWriter, error) {
	client, err := params.newClient(context.Background(), params.projectID, errorreporting.Config{
		ServiceName:    "kubernetes-history-inspector",
		ServiceVersion: constants.VERSION,
	}, option.WithAPIKey(params.apiKey))
	if err != nil {
		return nil, fmt.Errorf("failed to create cloud error reporting client: %w", err)
	}
	return &CloudErrorReportWriter{client: client}, nil
}

// WriteReportSync implements ReportWriter and logs write failures via slog.ErrorContext.
func (c *CloudErrorReportWriter) WriteReportSync(ctx context.Context, err error) {
	reportErr := c.client.ReportSync(ctx, errorreporting.Entry{
		Error: err,
	})
	if reportErr != nil {
		slog.ErrorContext(ctx, "failed to write error to Cloud Error Reporting", "error", reportErr)
	}
}
