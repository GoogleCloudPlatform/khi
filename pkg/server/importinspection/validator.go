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

package importinspection

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"os"

	"google.golang.org/protobuf/proto"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
)

// ValidateAndExtractMetadata validates that the file at the given path is a valid KHI v6 binary file
// and extracts the header metadata and general metadata map needed by InspectionTaskServer.
func ValidateAndExtractMetadata(filePath string) (*inspectionmetadata.HeaderMetadata, *typedmap.ReadonlyTypedMap, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	khiReader, err := khifilev6.NewReader(file)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid KHI file container: %w", err)
	}

	metadataMap := typedmap.NewTypedMap()
	var extractedHeader *inspectionmetadata.HeaderMetadata

	for metadataChunk, err := range metadataChunks(khiReader) {
		if err != nil {
			return nil, nil, err
		}
		if header := applyMetadataChunk(metadataChunk, metadataMap); header != nil {
			extractedHeader = header
		}
	}

	if extractedHeader == nil {
		return nil, nil, errors.New("header metadata not found in KHI file")
	}

	// Initialize default progress and error metadata for imported inspections.
	progress := inspectionmetadata.NewProgress()
	if err := progress.MarkDone(); err != nil {
		return nil, nil, fmt.Errorf("failed to mark imported progress done: %w", err)
	}
	typedmap.Set(metadataMap, inspectionmetadata.ProgressMetadataKey, progress)

	errorMetadata := inspectionmetadata.NewErrorMessageSetMetadata()
	typedmap.Set(metadataMap, inspectionmetadata.ErrorMessageSetMetadataKey, errorMetadata)

	return extractedHeader, metadataMap.AsReadonly(), nil
}

// applyMetadataChunk applies all items from a metadata chunk to metadataMap and returns the latest header metadata if present.
func applyMetadataChunk(metadataChunk *pb.MetadataChunk, metadataMap *typedmap.TypedMap) *inspectionmetadata.HeaderMetadata {
	var extractedHeader *inspectionmetadata.HeaderMetadata
	for _, item := range metadataChunk.GetMetadata() {
		if header := applyMetadataItem(item, metadataMap); header != nil {
			extractedHeader = header
		}
	}
	return extractedHeader
}

// applyMetadataItem extracts one protobuf metadata item into metadataMap and returns the header metadata when present.
func applyMetadataItem(item *pb.MetadataItem, metadataMap *typedmap.TypedMap) *inspectionmetadata.HeaderMetadata {
	var extractedHeader *inspectionmetadata.HeaderMetadata
	if pbHeader := item.GetHeader(); pbHeader != nil {
		extractedHeader = &inspectionmetadata.HeaderMetadata{
			InspectionType:         pbHeader.GetInspectionType(),
			InspectionName:         pbHeader.GetInspectionName(),
			InspectionTypeIconPath: pbHeader.GetInspectionTypeIconPath(),
			StartTimeUnixSeconds:   pbHeader.GetStartTimeUnixSeconds(),
			EndTimeUnixSeconds:     pbHeader.GetEndTimeUnixSeconds(),
			InspectTimeUnixSeconds: pbHeader.GetInspectTimeUnixSeconds(),
			SuggestedFileName:      pbHeader.GetSuggestedFilename(),
			FileSize:               int(pbHeader.GetFileSize()),
		}
		typedmap.Set(metadataMap, inspectionmetadata.HeaderMetadataKey, extractedHeader)
	}
	if pbQuery := item.GetQuery(); pbQuery != nil {
		// Merge queries across multiple MetadataItem_Query entries or MetadataChunks instead of overwriting earlier queries.
		queryMetadata, found := typedmap.Get(metadataMap, inspectionmetadata.QueryMetadataKey)
		if !found {
			queryMetadata = inspectionmetadata.NewQueryMetadata()
			typedmap.Set(metadataMap, inspectionmetadata.QueryMetadataKey, queryMetadata)
		}
		for _, query := range pbQuery.GetQueries() {
			queryMetadata.SetQuery(query.GetId(), query.GetName(), query.GetQuery())
		}
	}
	if pbVocab := item.GetFilterVocabulary(); pbVocab != nil {
		timelineTypes := make([]inspectionmetadata.TimelineTypeVocabulary, len(pbVocab.GetTimelineTypes()))
		for i, timelineType := range pbVocab.GetTimelineTypes() {
			timelineTypes[i] = inspectionmetadata.TimelineTypeVocabulary{
				Label:        timelineType.GetLabel(),
				NameCount:    int(timelineType.GetNameCount()),
				ExampleNames: timelineType.GetExampleNames(),
			}
		}
		vocabMetadata := inspectionmetadata.NewFilterVocabularyMetadata()
		vocabMetadata.Set(inspectionmetadata.FilterVocabulary{
			TimelineTypes: timelineTypes,
			LogTypes:      pbVocab.GetLogTypes(),
		})
		typedmap.Set(metadataMap, inspectionmetadata.FilterVocabularyMetadataKey, vocabMetadata)
	}
	return extractedHeader
}

// metadataChunks iterates over all MetadataChunk messages from the KHI reader.
func metadataChunks(khiReader *khifilev6.Reader) iter.Seq2[*pb.MetadataChunk, error] {
	return func(yield func(*pb.MetadataChunk, error) bool) {
		for {
			metadataChunk, err := nextMetadataChunk(khiReader)
			if errors.Is(err, io.EOF) {
				return
			}
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(metadataChunk, nil) {
				return
			}
		}
	}
}

// nextMetadataChunk reads chunks sequentially until the next metadata chunk, EOF, or a read/decompress/unmarshal error.
// Non-metadata chunks are skipped before gzip decompression.
func nextMetadataChunk(khiReader *khifilev6.Reader) (*pb.MetadataChunk, error) {
	for {
		rawChunk, err := khiReader.NextRawChunk()
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read chunk from KHI file: %w", err)
		}
		if rawChunk.Type != khifilev6.ChunkTypeMetadata {
			continue
		}
		var metadataChunk pb.MetadataChunk
		err = rawChunk.DecompressWith(func(data []byte) error {
			if err := proto.Unmarshal(data, &metadataChunk); err != nil {
				return fmt.Errorf("failed to unmarshal metadata chunk: %w", err)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("failed to decode metadata chunk: %w", err)
		}
		return &metadataChunk, nil
	}
}
