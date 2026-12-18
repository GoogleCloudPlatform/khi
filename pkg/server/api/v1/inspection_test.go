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

package apiv1

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/logestimator"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/generated"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// setupTestInspectionServer starts an HTTP test server that serves InspectionService backed by an inspection server
// with every inspection task registered.
// It cancels and waits for the inspections started during the test before the test ends.
func setupTestInspectionServer(
	t *testing.T,
	cycleDuration time.Duration,
	updateInterval time.Duration,
) (*httptest.Server, apiv1connect.InspectionServiceClient, *coreinspection.InspectionTaskServer) {
	t.Helper()
	logger.InitGlobalKHILogger()
	oldStore := upload.DefaultUploadFileStore
	upload.DefaultUploadFileStore = upload.NewUploadFileStore(upload.NewLocalUploadFileStoreProvider(t.TempDir()))
	t.Cleanup(func() {
		upload.DefaultUploadFileStore = oldStore
	})
	ioConfig, err := inspectioncore.NewIOConfigForTest()
	if err != nil {
		t.Fatalf("NewIOConfigForTest failed: %v", err)
	}
	server, err := coreinspection.NewServer(ioConfig)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	// A run goroutine that outlives its test registers task loggers while the next test replaces the process-global
	// logger in InitGlobalKHILogger, which is a data race.
	t.Cleanup(func() {
		for _, runner := range server.GetAllRunners() {
			if !runner.Started() {
				continue
			}
			// Cancel fails for a run that already finished, which only needs the wait below.
			_ = runner.Cancel()
			<-runner.Wait()
		}
	})
	err = generated.RegisterAllInspectionTasks(server)
	if err != nil {
		t.Fatalf("RegisterAllInspectionTasks failed: %v", err)
	}
	style.LockRegistry()

	serverImpl := NewInspectionServiceServerWithIntervals(server, cycleDuration, updateInterval)
	mux := http.NewServeMux()
	path, handler := apiv1connect.NewInspectionServiceHandler(serverImpl)
	mux.Handle(path, handler)

	ts := httptest.NewServer(mux)
	client := apiv1connect.NewInspectionServiceClient(ts.Client(), ts.URL)
	return ts, client, server
}

func TestInspectionServiceServer_GetInspectionTypes(t *testing.T) {
	testCases := []struct {
		name         string
		targetTypeId string
		wantFound    bool
	}{
		{
			name:         "registers and returns GKE inspection type",
			targetTypeId: "gcp-gke",
			wantFound:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, _ := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			res, err := client.GetInspectionTypes(context.Background(), connect.NewRequest(&apiv1.GetInspectionTypesRequest{}))
			if err != nil {
				t.Fatalf("GetInspectionTypes() unexpected error: %v", err)
			}

			found := false
			for _, typ := range res.Msg.GetTypes() {
				if typ.GetId() == tc.targetTypeId {
					found = true
					break
				}
			}

			if found != tc.wantFound {
				t.Errorf("inspection type %s found = %v, want %v", tc.targetTypeId, found, tc.wantFound)
			}
		})
	}
}

func TestInspectionServiceServer_CreateAndUpdateInspection(t *testing.T) {
	testCases := []struct {
		name         string
		typeId       string
		setupOther   func(server *coreinspection.InspectionTaskServer, tempDir string)
		updatedName  string
		wantCode     connect.Code
		wantName     string
		wantFilename string
		verifyAfter  func(t *testing.T, client apiv1connect.InspectionServiceClient)
	}{
		{
			name:         "creates inspection and updates name",
			typeId:       "gcp-gke",
			updatedName:  "My Custom Inspection",
			wantCode:     0,
			wantName:     "My Custom Inspection",
			wantFilename: "My Custom Inspection.khi",
		},
		{
			name:        "returns CodeInvalidArgument when renaming to empty string",
			typeId:      "gcp-gke",
			updatedName: "",
			wantCode:    connect.CodeInvalidArgument,
		},
		{
			name:        "returns CodeInvalidArgument when renaming to whitespace string",
			typeId:      "gcp-gke",
			updatedName: "   ",
			wantCode:    connect.CodeInvalidArgument,
		},
		{
			name:   "returns CodeAlreadyExists when renaming to name used by another inspection",
			typeId: "gcp-gke",
			setupOther: func(server *coreinspection.InspectionTaskServer, tempDir string) {
				filePath := filepath.Join(tempDir, "other.khi")
				_ = os.WriteFile(filePath, []byte("data"), 0644)
				store := inspectioncore.NewFileSystemInspectionResultRepository(filePath)
				md := typedmap.NewTypedMap()
				header := &inspectionmetadata.HeaderMetadata{
					InspectionType: "gcp-gke",
					InspectionName: "Existing Other Name",
				}
				typedmap.Set(md, inspectionmetadata.HeaderMetadataKey, header)
				server.RegisterImportedInspection("imported-other", store, md.AsReadonly())
			},
			updatedName: "Existing Other Name",
			wantCode:    connect.CodeAlreadyExists,
		},
		{
			name:         "releases old name when renamed to a new unique name",
			typeId:       "gcp-gke",
			updatedName:  "New Distinct Name",
			wantCode:     0,
			wantName:     "New Distinct Name",
			wantFilename: "New Distinct Name.khi",
			verifyAfter: func(t *testing.T, client apiv1connect.InspectionServiceClient) {
				_, err := client.UpdateInspection(context.Background(), connect.NewRequest(&apiv1.UpdateInspectionRequest{
					InspectionId: proto.String("imported-update-2"),
					Name:         proto.String("Initial Name"),
				}))
				if err != nil {
					t.Errorf("expected Initial Name to be released and usable, got: %v", err)
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, server := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			tempDir := t.TempDir()
			if tc.setupOther != nil {
				tc.setupOther(server, tempDir)
			}

			filePath := filepath.Join(tempDir, "result.khi")
			if err := os.WriteFile(filePath, []byte("test data"), 0644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			store := inspectioncore.NewFileSystemInspectionResultRepository(filePath)
			metadata := typedmap.NewTypedMap()
			header := &inspectionmetadata.HeaderMetadata{
				InspectionType: tc.typeId,
				InspectionName: "Initial Name",
			}
			typedmap.Set(metadata, inspectionmetadata.HeaderMetadataKey, header)
			server.RegisterImportedInspection("imported-update-1", store, metadata.AsReadonly())

			filePath2 := filepath.Join(tempDir, "result2.khi")
			if err := os.WriteFile(filePath2, []byte("test data 2"), 0644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			store2 := inspectioncore.NewFileSystemInspectionResultRepository(filePath2)
			metadata2 := typedmap.NewTypedMap()
			header2 := &inspectionmetadata.HeaderMetadata{
				InspectionType: tc.typeId,
				InspectionName: "Second Inspection",
			}
			typedmap.Set(metadata2, inspectionmetadata.HeaderMetadataKey, header2)
			server.RegisterImportedInspection("imported-update-2", store2, metadata2.AsReadonly())

			_, err := client.UpdateInspection(context.Background(), connect.NewRequest(&apiv1.UpdateInspectionRequest{
				InspectionId: proto.String("imported-update-1"),
				Name:         proto.String(tc.updatedName),
			}))
			if tc.wantCode != 0 {
				if gotCode := connect.CodeOf(err); gotCode != tc.wantCode {
					t.Errorf("UpdateInspection() code = %v, want %v (err = %v)", gotCode, tc.wantCode, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("UpdateInspection() unexpected error: %v", err)
			}

			runner := server.GetInspection("imported-update-1")
			if runner == nil {
				t.Fatalf("GetInspection(imported-update-1) returned nil")
			}
			md, err := runner.GetCurrentMetadata()
			if err != nil {
				t.Fatalf("GetCurrentMetadata() failed: %v", err)
			}
			gotHeader, found := typedmap.Get(md, inspectionmetadata.HeaderMetadataKey)
			if !found || gotHeader == nil {
				t.Fatal("HeaderMetadata not found")
			}

			if gotHeader.InspectionName != tc.wantName {
				t.Errorf("InspectionName = %q, want %q", gotHeader.InspectionName, tc.wantName)
			}
			if gotHeader.SuggestedFileName != tc.wantFilename {
				t.Errorf("SuggestedFileName = %q, want %q", gotHeader.SuggestedFileName, tc.wantFilename)
			}

			if tc.verifyAfter != nil {
				tc.verifyAfter(t, client)
			}
		})
	}
}

func TestInspectionServiceServer_InspectionFeatures(t *testing.T) {
	testCases := []struct {
		name         string
		typeId       string
		featureState bool
	}{
		{
			name:         "retrieves features and toggles state",
			typeId:       "gcp-gke",
			featureState: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, _ := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			createRes, err := client.CreateInspection(context.Background(), connect.NewRequest(&apiv1.CreateInspectionRequest{
				InspectionTypeId: proto.String(tc.typeId),
			}))
			if err != nil {
				t.Fatalf("CreateInspection() unexpected error: %v", err)
			}
			inspectionID := createRes.Msg.GetInspectionId()

			featRes, err := client.GetInspectionFeatures(context.Background(), connect.NewRequest(&apiv1.GetInspectionFeaturesRequest{
				InspectionId: proto.String(inspectionID),
			}))
			if err != nil {
				t.Fatalf("GetInspectionFeatures() unexpected error: %v", err)
			}
			features := featRes.Msg.GetFeatures()
			if len(features) == 0 {
				t.Fatal("GetInspectionFeatures() returned no features")
			}
			targetFeatureID := features[0].GetId()

			_, err = client.UpdateInspectionFeatures(context.Background(), connect.NewRequest(&apiv1.UpdateInspectionFeaturesRequest{
				InspectionId: proto.String(inspectionID),
				FeatureStates: map[string]bool{
					targetFeatureID: tc.featureState,
				},
			}))
			if err != nil {
				t.Fatalf("UpdateInspectionFeatures() unexpected error: %v", err)
			}

			featResAfter, err := client.GetInspectionFeatures(context.Background(), connect.NewRequest(&apiv1.GetInspectionFeaturesRequest{
				InspectionId: proto.String(inspectionID),
			}))
			if err != nil {
				t.Fatalf("GetInspectionFeatures() after update unexpected error: %v", err)
			}

			var found *apiv1.InspectionFeature
			for _, f := range featResAfter.Msg.GetFeatures() {
				if f.GetId() == targetFeatureID {
					found = f
					break
				}
			}
			if found == nil {
				t.Fatalf("feature %s not found in features list", targetFeatureID)
			}
			if found.GetEnabled() != tc.featureState {
				t.Errorf("feature enabled = %v, want %v", found.GetEnabled(), tc.featureState)
			}
		})
	}
}

func TestInspectionServiceServer_GetAndWatchInspections(t *testing.T) {
	testCases := []struct {
		name          string
		cycleDuration time.Duration
		interval      time.Duration
	}{
		{
			name:          "streams initial snapshot then expires cycle",
			cycleDuration: 50 * time.Millisecond,
			interval:      10 * time.Millisecond,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, server := setupTestInspectionServer(t, tc.cycleDuration, tc.interval)
			defer ts.Close()

			filePath := filepath.Join(t.TempDir(), "result.khi")
			if err := os.WriteFile(filePath, []byte("test data"), 0644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			store := inspectioncore.NewFileSystemInspectionResultRepository(filePath)
			metadata := typedmap.NewTypedMap()
			header := &inspectionmetadata.HeaderMetadata{
				InspectionType: "gcp-gke",
				InspectionName: "Imported Run",
			}
			typedmap.Set(metadata, inspectionmetadata.HeaderMetadataKey, header)
			server.RegisterImportedInspection("imported-1", store, metadata.AsReadonly())

			// Test GetInspections (snapshot)
			getRes, err := client.GetInspections(context.Background(), connect.NewRequest(&apiv1.GetInspectionsRequest{}))
			if err != nil {
				t.Fatalf("GetInspections() unexpected error: %v", err)
			}
			if len(getRes.Msg.GetInspections()) != 1 {
				t.Fatalf("GetInspections() count = %d, want 1", len(getRes.Msg.GetInspections()))
			}
			if getRes.Msg.GetInspections()[0].GetId() != "imported-1" {
				t.Errorf("inspection ID = %q, want %q", getRes.Msg.GetInspections()[0].GetId(), "imported-1")
			}

			// Test PullInspections (pull snapshot)
			pullRes, err := client.PullInspections(context.Background(), connect.NewRequest(&apiv1.PullInspectionsRequest{}))
			if err != nil {
				t.Fatalf("PullInspections() unexpected error: %v", err)
			}
			if len(pullRes.Msg.GetInspections()) != 1 {
				t.Fatalf("PullInspections() count = %d, want 1", len(pullRes.Msg.GetInspections()))
			}
			if pullRes.Msg.GetInspections()[0].GetId() != "imported-1" {
				t.Errorf("PullInspections inspection ID = %q, want %q", pullRes.Msg.GetInspections()[0].GetId(), "imported-1")
			}

			// Test WatchInspections (stream)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			stream, err := client.WatchInspections(ctx, connect.NewRequest(&apiv1.WatchInspectionsRequest{}))
			if err != nil {
				t.Fatalf("WatchInspections() unexpected error: %v", err)
			}

			receivedCount := 0
			var firstItem *apiv1.InspectionListItem
			for stream.Receive() {
				receivedCount++
				if firstItem == nil && len(stream.Msg().GetInspections()) > 0 {
					firstItem = stream.Msg().GetInspections()[0]
				}
			}

			if receivedCount < 1 {
				t.Errorf("received count = %d, want at least 1", receivedCount)
			}
			if firstItem == nil || firstItem.GetId() != "imported-1" {
				t.Errorf("stream item = %v, want ID imported-1", firstItem)
			}
			if stream.Err() != nil {
				t.Errorf("stream.Err() = %v, want nil on cycle completion", stream.Err())
			}
		})
	}
}

func TestInspectionServiceServer_GetInspectionDataChunk(t *testing.T) {
	testCases := []struct {
		name          string
		data          []byte
		offset        int64
		maxSize       int64
		wantData      []byte
		wantTotalSize int64
		wantErrCode   connect.Code
	}{
		{
			name:          "reads full data chunk",
			data:          []byte("hello world 1234567890"),
			offset:        0,
			maxSize:       1024,
			wantData:      []byte("hello world 1234567890"),
			wantTotalSize: 22,
		},
		{
			name:          "reads partial data chunk with offset",
			data:          []byte("hello world 1234567890"),
			offset:        6,
			maxSize:       5,
			wantData:      []byte("world"),
			wantTotalSize: 22,
		},
		{
			name:        "returns invalid argument error for negative offset",
			data:        []byte("hello world"),
			offset:      -1,
			maxSize:     5,
			wantErrCode: connect.CodeInvalidArgument,
		},
		{
			name:        "returns invalid argument error when offset exceeds file size",
			data:        []byte("hello world"),
			offset:      100,
			maxSize:     5,
			wantErrCode: connect.CodeInvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, server := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			filePath := filepath.Join(t.TempDir(), "result.khi")
			if err := os.WriteFile(filePath, tc.data, 0644); err != nil {
				t.Fatalf("WriteFile failed: %v", err)
			}
			store := inspectioncore.NewFileSystemInspectionResultRepository(filePath)
			metadata := typedmap.NewTypedMap()
			server.RegisterImportedInspection("data-test-1", store, metadata.AsReadonly())

			res, err := client.GetInspectionDataChunk(context.Background(), connect.NewRequest(&apiv1.GetInspectionDataChunkRequest{
				InspectionId: proto.String("data-test-1"),
				OffsetBytes:  proto.Int64(tc.offset),
				MaxSizeBytes: proto.Int64(tc.maxSize),
			}))
			if tc.wantErrCode != 0 {
				if err == nil {
					t.Fatalf("GetInspectionDataChunk() expected error, got nil")
				}
				if connect.CodeOf(err) != tc.wantErrCode {
					t.Errorf("GetInspectionDataChunk() code = %v, want %v", connect.CodeOf(err), tc.wantErrCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("GetInspectionDataChunk() unexpected error: %v", err)
			}

			if res.Msg.GetTotalFileSizeBytes() != tc.wantTotalSize {
				t.Errorf("TotalFileSizeBytes = %d, want %d", res.Msg.GetTotalFileSizeBytes(), tc.wantTotalSize)
			}
			if !bytes.Equal(res.Msg.GetData(), tc.wantData) {
				t.Errorf("Data = %q, want %q", string(res.Msg.GetData()), string(tc.wantData))
			}
		})
	}
}

func TestInspectionServiceServer_DryRunInspection(t *testing.T) {
	testCases := []struct {
		name   string
		typeId string
	}{
		{
			name:   "performs dry run and returns form fields",
			typeId: "gcp-gke",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, _ := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			createRes, err := client.CreateInspection(context.Background(), connect.NewRequest(&apiv1.CreateInspectionRequest{
				InspectionTypeId: proto.String(tc.typeId),
			}))
			if err != nil {
				t.Fatalf("CreateInspection() unexpected error: %v", err)
			}
			inspectionID := createRes.Msg.GetInspectionId()

			dryRunRes, err := client.DryRunInspection(context.Background(), connect.NewRequest(&apiv1.DryRunInspectionRequest{
				InspectionId: proto.String(inspectionID),
				Parameters:   &apiv1.InspectionParameters{},
			}))
			if err != nil {
				t.Fatalf("DryRunInspection() unexpected error: %v", err)
			}

			if len(dryRunRes.Msg.GetForm()) == 0 {
				t.Errorf("DryRunInspection() form fields are empty")
			}
		})
	}
}

// TestInspectionServiceServer_CancelInspection verifies that CancelInspection rejects an inspection that was never
// started and accepts an inspection whose run is still in flight.
func TestInspectionServiceServer_CancelInspection(t *testing.T) {
	testCases := []struct {
		name         string
		typeId       string
		startFirst   bool
		wantCode     connect.Code
		wantErrorMsg string
	}{
		{
			name:         "returns failed precondition when cancelling unstarted task",
			typeId:       "gcp-gke",
			startFirst:   false,
			wantCode:     connect.CodeFailedPrecondition,
			wantErrorMsg: "this task is not yet started",
		},
		{
			name:         "cancels started inspection run successfully",
			typeId:       "gcp-gke",
			startFirst:   true,
			wantCode:     0,
			wantErrorMsg: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, server := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()
			// Holds a run until it is cancelled. Without it, the run with empty parameters fails validation on its own
			// and can finish before CancelInspection arrives, which turns the request into an already-finished error.
			server.AddInspectionInterceptor(func(ctx context.Context, _ *inspectioncore.InspectionRequest, next func(context.Context) error) error {
				<-ctx.Done()
				return next(ctx)
			})

			createRes, err := client.CreateInspection(context.Background(), connect.NewRequest(&apiv1.CreateInspectionRequest{
				InspectionTypeId: proto.String(tc.typeId),
			}))
			if err != nil {
				t.Fatalf("CreateInspection() unexpected error: %v", err)
			}
			inspectionID := createRes.Msg.GetInspectionId()

			if tc.startFirst {
				_, err = client.RunInspection(context.Background(), connect.NewRequest(&apiv1.RunInspectionRequest{
					InspectionId: proto.String(inspectionID),
					Parameters:   &apiv1.InspectionParameters{},
				}))
				if err != nil {
					t.Fatalf("RunInspection() unexpected error: %v", err)
				}
			}

			_, err = client.CancelInspection(context.Background(), connect.NewRequest(&apiv1.CancelInspectionRequest{
				InspectionId: proto.String(inspectionID),
			}))
			if tc.wantCode != 0 {
				if err == nil {
					t.Fatal("CancelInspection() expected error, got nil")
				}

				var connErr *connect.Error
				if !errors.As(err, &connErr) {
					t.Fatalf("expected connect.Error, got %T: %v", err, err)
				}
				if connErr.Code() != tc.wantCode {
					t.Errorf("CancelInspection() error code = %v, want %v", connErr.Code(), tc.wantCode)
				}
				if diff := cmp.Diff(tc.wantErrorMsg, connErr.Message()); diff != "" {
					t.Errorf("CancelInspection() error message mismatch (-want +got):\n%s", diff)
				}
			} else if err != nil {
				t.Fatalf("CancelInspection() unexpected error: %v", err)
			}
		})
	}
}

func TestInspectionServiceServer_GetInspectionMetadata(t *testing.T) {
	estCount := int64(5000)
	testCases := []struct {
		name           string
		header         *inspectionmetadata.HeaderMetadata
		queries        []*inspectionmetadata.QueryItem
		jobCommand     *inspectionmetadata.JobModeCommandMetadata
		wantHeader     *apiv1.InspectionHeader
		wantQueries    []*apiv1.InspectionQuery
		wantJobCommand *apiv1.InspectionJobCommand
	}{
		{
			name: "returns inspection metadata",
			header: &inspectionmetadata.HeaderMetadata{
				InspectionType:    "gcp-gke",
				InspectionName:    "Test Run",
				SuggestedFileName: "Test Run.khi",
				FileSize:          1234,
			},
			queries: []*inspectionmetadata.QueryItem{
				{
					Id:             "q1",
					Name:           "Query 1",
					Query:          "resource.type=k8s",
					EstimatedCount: &estCount,
					Incomplete:     false,
					Pending:        true,
				},
				{
					Id:         "q2",
					Name:       "Query 2",
					Query:      "resource.type=gce_instance",
					Preset:     logestimator.EstimatedCountPresetFew,
					Incomplete: false,
					Pending:    false,
				},
			},
			jobCommand: inspectionmetadata.NewJobModeCommandMetadata("./khi --job-mode --job-inspection-type=\"gcp-gke\""),
			wantHeader: &apiv1.InspectionHeader{
				InspectionType:         proto.String("gcp-gke"),
				InspectionName:         proto.String("Test Run"),
				InspectionTypeIconPath: proto.String(""),
				StartTimeUnixSeconds:   proto.Int64(0),
				EndTimeUnixSeconds:     proto.Int64(0),
				InspectTimeUnixSeconds: proto.Int64(0),
				SuggestedFilename:      proto.String("Test Run.khi"),
				FileSize:               proto.Int64(1234),
			},
			wantQueries: []*apiv1.InspectionQuery{
				{
					Id:                   proto.String("q1"),
					Name:                 proto.String("Query 1"),
					Query:                proto.String("resource.type=k8s"),
					EstimatedCount:       proto.Int64(5000),
					Incomplete:           proto.Bool(false),
					Pending:              proto.Bool(true),
					EstimatedCountPreset: apiv1.EstimatedCountPreset_ESTIMATED_COUNT_PRESET_UNSPECIFIED.Enum(),
				},
				{
					Id:                   proto.String("q2"),
					Name:                 proto.String("Query 2"),
					Query:                proto.String("resource.type=gce_instance"),
					Incomplete:           proto.Bool(false),
					Pending:              proto.Bool(false),
					EstimatedCountPreset: apiv1.EstimatedCountPreset_ESTIMATED_COUNT_PRESET_FEW.Enum(),
				},
			},
			wantJobCommand: &apiv1.InspectionJobCommand{
				Command: proto.String("./khi --job-mode --job-inspection-type=\"gcp-gke\""),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, server := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			filePath := filepath.Join(t.TempDir(), "result.khi")
			_ = os.WriteFile(filePath, []byte("data"), 0644)
			store := inspectioncore.NewFileSystemInspectionResultRepository(filePath)
			metadata := typedmap.NewTypedMap()
			typedmap.Set(metadata, inspectionmetadata.HeaderMetadataKey, tc.header)
			if tc.queries != nil {
				queryMD := inspectionmetadata.NewQueryMetadata()
				queryMD.Queries = tc.queries
				typedmap.Set(metadata, inspectionmetadata.QueryMetadataKey, queryMD)
			}
			if tc.jobCommand != nil {
				typedmap.Set(metadata, inspectionmetadata.JobModeCommandMetadataKey, tc.jobCommand)
			}
			server.RegisterImportedInspection("metadata-test-1", store, metadata.AsReadonly())

			res, err := client.GetInspectionMetadata(context.Background(), connect.NewRequest(&apiv1.GetInspectionMetadataRequest{
				InspectionId: proto.String("metadata-test-1"),
			}))
			if err != nil {
				t.Fatalf("GetInspectionMetadata() unexpected error: %v", err)
			}

			if diff := cmp.Diff(tc.wantHeader, res.Msg.GetHeader(), protocmp.Transform()); diff != "" {
				t.Errorf("header mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantQueries, res.Msg.GetQueries(), protocmp.Transform()); diff != "" {
				t.Errorf("queries mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantJobCommand, res.Msg.GetJobCommand(), protocmp.Transform()); diff != "" {
				t.Errorf("jobCommand mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInspectionServiceServer_RunInspection(t *testing.T) {
	testCases := []struct {
		name   string
		typeId string
	}{
		{
			name:   "initiates inspection run successfully and does not cancel on request completion",
			typeId: "gcp-gke",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, server := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()

			createRes, err := client.CreateInspection(context.Background(), connect.NewRequest(&apiv1.CreateInspectionRequest{
				InspectionTypeId: proto.String(tc.typeId),
			}))
			if err != nil {
				t.Fatalf("CreateInspection() unexpected error: %v", err)
			}
			inspectionID := createRes.Msg.GetInspectionId()

			reqCtx, reqCancel := context.WithCancel(context.Background())
			_, err = client.RunInspection(reqCtx, connect.NewRequest(&apiv1.RunInspectionRequest{
				InspectionId: proto.String(inspectionID),
				Parameters:   &apiv1.InspectionParameters{},
			}))
			reqCancel() // Cancel caller context immediately to simulate HTTP request lifecycle completion.
			if err != nil {
				t.Fatalf("RunInspection() unexpected error: %v", err)
			}

			task := server.GetInspection(inspectionID)
			if task == nil {
				t.Fatalf("inspection %s was not found", inspectionID)
			}
			<-task.Wait()

			md, err := task.GetCurrentMetadata()
			if err != nil {
				t.Fatalf("GetCurrentMetadata() unexpected error: %v", err)
			}
			progress, found := typedmap.Get(md, inspectionmetadata.ProgressMetadataKey)
			if !found {
				t.Fatalf("progress metadata not found")
			}
			snap := progress.Snapshot()
			if snap.Phase == inspectionmetadata.TaskPhaseCancelled {
				t.Errorf("task cancellation status: got phase %v, want not %v", snap.Phase, inspectionmetadata.TaskPhaseCancelled)
			}
		})
	}
}

func TestConvertFormFields_Checkbox(t *testing.T) {
	testCases := []struct {
		name  string
		input []inspectionmetadata.ParameterFormField
		want  []*apiv1.FormField
	}{
		{
			name: "converts checkbox form field",
			input: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.CheckboxParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "checkbox-field",
						Label:       "Enable feature",
						Description: "Whether feature should be enabled",
						Hint:        "Optional hint",
						HintType:    inspectionmetadata.Info,
						Priority:    1,
					},
					Readonly: false,
					Default:  true,
				},
			},
			want: []*apiv1.FormField{
				{
					Id:          proto.String("checkbox-field"),
					Label:       proto.String("Enable feature"),
					Description: proto.String("Whether feature should be enabled"),
					Hint:        proto.String("Optional hint"),
					HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_INFO.Enum(),
					Pending:     proto.Bool(false),
					Kind: &apiv1.FormField_Checkbox{
						Checkbox: &apiv1.CheckboxFormField{
							Readonly:     proto.Bool(false),
							DefaultValue: proto.Bool(true),
						},
					},
				},
			},
		},
		{
			name: "converts checkbox form field with pending true",
			input: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.CheckboxParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "checkbox-field",
						Label:       "Enable feature",
						Description: "Whether feature should be enabled",
						Hint:        "Optional hint",
						HintType:    inspectionmetadata.Info,
						Priority:    1,
						Pending:     true,
					},
					Readonly: false,
					Default:  true,
				},
			},
			want: []*apiv1.FormField{
				{
					Id:          proto.String("checkbox-field"),
					Label:       proto.String("Enable feature"),
					Description: proto.String("Whether feature should be enabled"),
					Hint:        proto.String("Optional hint"),
					HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_INFO.Enum(),
					Pending:     proto.Bool(true),
					Kind: &apiv1.FormField_Checkbox{
						Checkbox: &apiv1.CheckboxFormField{
							Readonly:     proto.Bool(false),
							DefaultValue: proto.Bool(true),
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := convertFormFields(tc.input)
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("convertFormFields() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestConvertParametersToMap_Checkbox(t *testing.T) {
	testCases := []struct {
		name  string
		input *apiv1.InspectionParameters
		want  map[string]any
	}{
		{
			name: "converts checkbox parameter values",
			input: &apiv1.InspectionParameters{
				Parameters: []*apiv1.ParameterValue{
					{
						Id: proto.String("enabled"),
						Value: &apiv1.ParameterValue_CheckboxValue{
							CheckboxValue: &apiv1.CheckboxParameterValue{
								Value: proto.Bool(true),
							},
						},
					},
					{
						Id: proto.String("disabled"),
						Value: &apiv1.ParameterValue_CheckboxValue{
							CheckboxValue: &apiv1.CheckboxParameterValue{
								Value: proto.Bool(false),
							},
						},
					},
				},
			},
			want: map[string]any{
				"enabled":  true,
				"disabled": false,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := convertParametersToMap(tc.input)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("convertParametersToMap() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestConvertFormFields_Callout(t *testing.T) {
	testCases := []struct {
		name  string
		input []inspectionmetadata.ParameterFormField
		want  []*apiv1.FormField
	}{
		{
			name: "converts info, warning, and error callout form fields",
			input: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "log-volume-advisory",
						Type:        inspectionmetadata.Callout,
						Label:       "Log Volume Advisory",
						Description: "Applies when querying long durations.",
						Hint:        "Queries spanning over 6 hours may take longer to complete.",
						HintType:    inspectionmetadata.Info,
						Priority:    10,
					},
				},
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "api-quota-warning",
						Type:        inspectionmetadata.Callout,
						Label:       "API Quota Warning",
						Description: "",
						Hint:        "Cloud Logging read quota is below recommended threshold.",
						HintType:    inspectionmetadata.Warning,
						Pending:     true,
					},
				},
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "default-severity-callout",
						Type:     inspectionmetadata.Callout,
						Label:    "Cluster Prerequisites",
						Hint:     "Audit log queries use UTC timestamps.",
						HintType: "",
					},
				},
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "cluster-prereqs",
						Type:     inspectionmetadata.Group,
						Label:    "Cluster Prerequisites",
						HintType: inspectionmetadata.None,
					},
					Collapsible:        true,
					CollapsedByDefault: false,
					Children: []inspectionmetadata.ParameterFormField{
						inspectionmetadata.CalloutParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "missing-log-bucket",
								Type:     inspectionmetadata.Callout,
								Label:    "Missing Required Log Bucket",
								Hint:     "Required log bucket was not found in the target project.",
								HintType: inspectionmetadata.Error,
							},
						},
					},
				},
			},
			want: []*apiv1.FormField{
				{
					Id:          proto.String("log-volume-advisory"),
					Label:       proto.String("Log Volume Advisory"),
					Description: proto.String("Applies when querying long durations."),
					Hint:        proto.String("Queries spanning over 6 hours may take longer to complete."),
					HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_INFO.Enum(),
					Pending:     proto.Bool(false),
					Kind: &apiv1.FormField_Callout{
						Callout: &apiv1.CalloutFormField{},
					},
				},
				{
					Id:          proto.String("api-quota-warning"),
					Label:       proto.String("API Quota Warning"),
					Description: proto.String(""),
					Hint:        proto.String("Cloud Logging read quota is below recommended threshold."),
					HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_WARNING.Enum(),
					Pending:     proto.Bool(true),
					Kind: &apiv1.FormField_Callout{
						Callout: &apiv1.CalloutFormField{},
					},
				},
				{
					Id:          proto.String("default-severity-callout"),
					Label:       proto.String("Cluster Prerequisites"),
					Description: proto.String(""),
					Hint:        proto.String("Audit log queries use UTC timestamps."),
					HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_INFO.Enum(),
					Pending:     proto.Bool(false),
					Kind: &apiv1.FormField_Callout{
						Callout: &apiv1.CalloutFormField{},
					},
				},
				{
					Id:          proto.String("cluster-prereqs"),
					Label:       proto.String("Cluster Prerequisites"),
					Description: proto.String(""),
					Hint:        proto.String(""),
					HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_NONE.Enum(),
					Pending:     proto.Bool(false),
					Kind: &apiv1.FormField_Group{
						Group: &apiv1.GroupFormField{
							Collapsible:        proto.Bool(true),
							CollapsedByDefault: proto.Bool(false),
							Children: []*apiv1.FormField{
								{
									Id:          proto.String("missing-log-bucket"),
									Label:       proto.String("Missing Required Log Bucket"),
									Description: proto.String(""),
									Hint:        proto.String("Required log bucket was not found in the target project."),
									HintType:    apiv1.ParameterHintType_PARAMETER_HINT_TYPE_ERROR.Enum(),
									Pending:     proto.Bool(false),
									Kind: &apiv1.FormField_Callout{
										Callout: &apiv1.CalloutFormField{},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := convertFormFields(tc.input)
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("convertFormFields() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestInspectionServiceServer_GetInspectionFeaturesCatalog verifies that GetInspectionFeatures returns sorted axes along with default_enabled, labels, and notes for registered inspection types.
func TestInspectionServiceServer_GetInspectionFeaturesCatalog(t *testing.T) {
	testCases := []struct {
		name           string
		typeID         string
		wantAxisKeys   []string
		wantNoteExists bool
	}{
		// Returns domain, source, and cost axes sorted by order and populates labels and advisory notes on GKE features.
		{
			name:           "gcp-gke includes sorted axes labels and notes",
			typeID:         "gcp-gke",
			wantAxisKeys:   []string{"domain", "source", "cost"},
			wantNoteExists: true,
		},
		// Returns all active axes for OSS Kubernetes log files where features share domain, source, and cost values.
		{
			name:           "oss-kubernetes-from-files includes sorted axes and labels",
			typeID:         "oss-kubernetes-from-files",
			wantAxisKeys:   []string{"domain", "source", "cost"},
			wantNoteExists: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts, client, _ := setupTestInspectionServer(t, 30*time.Second, 1*time.Second)
			defer ts.Close()
			createRes, err := client.CreateInspection(context.Background(), connect.NewRequest(&apiv1.CreateInspectionRequest{
				InspectionTypeId: proto.String(tc.typeID),
			}))
			if err != nil {
				t.Fatalf("CreateInspection(%q) unexpected error: %v", tc.typeID, err)
			}

			res, err := client.GetInspectionFeatures(context.Background(), connect.NewRequest(&apiv1.GetInspectionFeaturesRequest{
				InspectionId: proto.String(createRes.Msg.GetInspectionId()),
			}))

			if err != nil {
				t.Fatalf("GetInspectionFeatures() unexpected error: %v", err)
			}
			gotAxisKeys := make([]string, 0, len(res.Msg.GetAxes()))
			for i, axis := range res.Msg.GetAxes() {
				gotAxisKeys = append(gotAxisKeys, axis.GetKey())
				if i > 0 && axis.GetOrder() < res.Msg.GetAxes()[i-1].GetOrder() {
					t.Errorf("axes[%d].order (%d) < axes[%d].order (%d)", i, axis.GetOrder(), i-1, res.Msg.GetAxes()[i-1].GetOrder())
				}
			}
			if diff := cmp.Diff(tc.wantAxisKeys, gotAxisKeys); diff != "" {
				t.Errorf("axis keys mismatch (-want +got):\n%s", diff)
			}
			hasDefault := false
			hasNote := false
			for _, feature := range res.Msg.GetFeatures() {
				if len(feature.GetLabels()) != len(tc.wantAxisKeys) {
					t.Errorf("feature %q has %d labels, want %d", feature.GetId(), len(feature.GetLabels()), len(tc.wantAxisKeys))
				}
				if feature.GetDefaultEnabled() != feature.GetEnabled() {
					t.Errorf("feature %q default_enabled = %v, enabled = %v", feature.GetId(), feature.GetDefaultEnabled(), feature.GetEnabled())
				}
				if feature.GetDefaultEnabled() {
					hasDefault = true
				}
				if len(feature.GetNotes()) > 0 {
					hasNote = true
				}
			}
			if !hasDefault {
				t.Errorf("expected at least one default-enabled feature for %q", tc.typeID)
			}
			if hasNote != tc.wantNoteExists {
				t.Errorf("hasNote = %v, want %v", hasNote, tc.wantNoteExists)
			}
		})
	}
}

// TestConvertFeatureChipTone verifies that every FeatureChipTone value maps to its corresponding protobuf enum value.
func TestConvertFeatureChipTone(t *testing.T) {
	testCases := []struct {
		name string
		tone inspectioncore.FeatureChipTone
		want apiv1.FeatureChipTone
	}{
		// Maps neutral tone.
		{name: "neutral", tone: inspectioncore.FeatureChipToneNeutral, want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_NEUTRAL},
		// Maps outlined tone.
		{name: "outlined", tone: inspectioncore.FeatureChipToneOutlined, want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_OUTLINED},
		// Maps positive tone.
		{name: "positive", tone: inspectioncore.FeatureChipTonePositive, want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_POSITIVE},
		// Maps caution tone.
		{name: "caution", tone: inspectioncore.FeatureChipToneCaution, want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_CAUTION},
		// Maps danger tone.
		{name: "danger", tone: inspectioncore.FeatureChipToneDanger, want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_DANGER},
		// Maps accent tone.
		{name: "accent", tone: inspectioncore.FeatureChipToneAccent, want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_ACCENT},
		// Maps unknown tones to unspecified.
		{name: "unknown", tone: inspectioncore.FeatureChipTone("custom"), want: apiv1.FeatureChipTone_FEATURE_CHIP_TONE_UNSPECIFIED},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := convertFeatureChipTone(tc.tone)

			if got != tc.want {
				t.Errorf("convertFeatureChipTone(%q) = %v, want %v", tc.tone, got, tc.want)
			}
		})
	}
}

// TestConvertFeatureAxes verifies that convertFeatureAxes preserves axis metadata and converts every nested FeatureAxisValue field.
func TestConvertFeatureAxes(t *testing.T) {
	testCases := []struct {
		name string
		axes []inspectioncore.FeatureAxis
		want []*apiv1.FeatureAxis
	}{
		// Converts axis metadata and ordered axis values including tone, icon, description, and show_dot flags.
		{
			name: "axis with multiple values",
			axes: []inspectioncore.FeatureAxis{
				{
					Key:                "cost",
					Label:              "By cost",
					Order:              300,
					DefaultValue:       "Light",
					ShowChipForDefault: true,
					ShowHeaderIcon:     true,
					Values: []inspectioncore.FeatureAxisValue{
						{
							Value:       "Light",
							Description: "Low volume",
							Tone:        inspectioncore.FeatureChipTonePositive,
							Icon:        "signal_cellular_alt_1_bar",
							ShowDot:     true,
						},
						{
							Value:       "Heavy",
							Description: "Can be very large",
							Tone:        inspectioncore.FeatureChipToneDanger,
							Icon:        "signal_cellular_alt",
							ShowDot:     false,
						},
					},
				},
			},
			want: []*apiv1.FeatureAxis{
				{
					Key:                proto.String("cost"),
					Label:              proto.String("By cost"),
					Order:              proto.Int32(300),
					DefaultValue:       proto.String("Light"),
					ShowChipForDefault: proto.Bool(true),
					ShowHeaderIcon:     proto.Bool(true),
					Values: []*apiv1.FeatureAxisValue{
						{
							Value:       proto.String("Light"),
							Description: proto.String("Low volume"),
							Tone:        apiv1.FeatureChipTone_FEATURE_CHIP_TONE_POSITIVE.Enum(),
							Icon:        proto.String("signal_cellular_alt_1_bar"),
							ShowDot:     proto.Bool(true),
						},
						{
							Value:       proto.String("Heavy"),
							Description: proto.String("Can be very large"),
							Tone:        apiv1.FeatureChipTone_FEATURE_CHIP_TONE_DANGER.Enum(),
							Icon:        proto.String("signal_cellular_alt"),
							ShowDot:     proto.Bool(false),
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := convertFeatureAxes(tc.axes)

			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("convertFeatureAxes() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
