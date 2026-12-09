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

package khifilev6

import (
	"sync"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile"
	pbv6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
)

var (
	_ ReadonlyPool = (*ReadonlyInternPool)(nil)
	_ flatSpanPool = (*ReadonlyInternPool)(nil)
)

// ReadonlyPool defines the common read-only lookup interface implemented by InternPool and ReadonlyInternPool.
type ReadonlyPool interface {
	// ResolveStringFromID returns the string corresponding to the given ID.
	ResolveStringFromID(id uint32) string
	// ResolveFieldSetFromID returns the field path string IDs corresponding to the given field set ID.
	ResolveFieldSetFromID(id uint32) []uint32
	// ResolveStructFromID returns the InternedStruct corresponding to the given struct ID.
	ResolveStructFromID(id uint32) *pb.InternedStruct
	// ResolveStructStringField resolves the string value at fieldPath within structID.
	ResolveStructStringField(structID uint32, fieldPath ...string) (string, bool)
}

// ReadonlyInternPool provides read-only, memory-optimized access to interned strings, field path sets, and structs.
// It stores strings and field sets directly in compact slice arrays indexed by ID, eliminating map hashing and
// pointer indirection, and delegates struct storage to a pointer-free FlatStructStore.
type ReadonlyInternPool struct {
	mu            sync.RWMutex
	clientStrings []string
	serverStrings []string
	fieldSets     [][]uint32
	flatStructs   *FlatStructStore
}

// NewReadonlyInternPool instantiates an empty ReadonlyInternPool.
func NewReadonlyInternPool() *ReadonlyInternPool {
	return &ReadonlyInternPool{
		flatStructs: NewFlatStructStore(),
	}
}

// IngestChunk adds strings, field path sets, and structs from an InterningPoolChunk into the pool.
// Client strings (< ServerStringIDBase) and server strings (>= ServerStringIDBase) are stored
// in separate slices to avoid multi-gigabyte sparse allocations from the 0x80000000 offset.
func (p *ReadonlyInternPool) IngestChunk(chunk *pbv6.InterningPoolChunk) {
	if chunk == nil {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	// 1. Strings
	for _, str := range chunk.Strings {
		if str == nil || str.Id == nil || str.Value == nil {
			continue
		}
		idVal := *str.Id
		if idVal >= id.ServerStringIDBase {
			sIdx := idVal - id.ServerStringIDBase
			p.serverStrings = ensureCapacity(p.serverStrings, sIdx)
			p.serverStrings[sIdx] = *str.Value
		} else {
			p.clientStrings = ensureCapacity(p.clientStrings, idVal)
			p.clientStrings[idVal] = *str.Value
		}
	}

	// 2. FieldPathSets
	for _, fs := range chunk.FieldPathSets {
		if fs == nil || fs.Id == nil {
			continue
		}
		p.fieldSets = ensureCapacity(p.fieldSets, *fs.Id)
		p.fieldSets[*fs.Id] = fs.FieldPathStringIds
	}

	// 3. Structs
	p.flatStructs.StoreProtoBatch(chunk.Structs)
}

// ResolveStringFromID returns the string corresponding to the given string ID, or empty string if not found.
func (p *ReadonlyInternPool) ResolveStringFromID(idVal uint32) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if idVal >= id.ServerStringIDBase {
		sIdx := idVal - id.ServerStringIDBase
		if int(sIdx) < len(p.serverStrings) {
			return p.serverStrings[sIdx]
		}
		return ""
	}
	if int(idVal) < len(p.clientStrings) {
		return p.clientStrings[idVal]
	}
	return ""
}

// ResolveFieldSetFromID returns the field path string IDs corresponding to the given field set ID.
func (p *ReadonlyInternPool) ResolveFieldSetFromID(id uint32) []uint32 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if int(id) < len(p.fieldSets) {
		return p.fieldSets[id]
	}
	return nil
}

// ResolveStructFromID resolves an interned struct by its ID, reconstructing its Protobuf representation.
func (p *ReadonlyInternPool) ResolveStructFromID(id uint32) *pb.InternedStruct {
	return p.flatStructs.ResolveStruct(id)
}

// ResolveStructStringField resolves the string value at fieldPath in structID without materializing the struct AST.
//
// Returns ("", false) when structID or fieldPath is missing, or when the target field does not hold a string value.
func (p *ReadonlyInternPool) ResolveStructStringField(structID uint32, fieldPath ...string) (string, bool) {
	return resolveStructStringField(p, structID, fieldPath)
}

// FlatStructStore returns the underlying FlatStructStore.
func (p *ReadonlyInternPool) FlatStructStore() *FlatStructStore {
	return p.flatStructs
}

// HasStruct checks whether a struct with the given ID exists in the pool.
func (p *ReadonlyInternPool) HasStruct(id uint32) bool {
	return p.flatStructs.Has(id)
}

// AllStructIDs returns a slice of all stored struct IDs in the pool.
func (p *ReadonlyInternPool) AllStructIDs() []uint32 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.flatStructs.AllIDs()
}

// ClientStrings returns a copy of the client-visible interned string table indexed by string ID.
func (p *ReadonlyInternPool) ClientStrings() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.clientStrings) == 0 {
		return nil
	}
	out := make([]string, len(p.clientStrings))
	copy(out, p.clientStrings)
	return out
}

// ServerStrings returns a copy of the server-only interned string table indexed by offset from ServerStringIDBase.
func (p *ReadonlyInternPool) ServerStrings() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.serverStrings) == 0 {
		return nil
	}
	out := make([]string, len(p.serverStrings))
	copy(out, p.serverStrings)
	return out
}

// EstimatedMemoryBytes returns the estimated in-memory footprint of interned strings, field path sets, and flat structs in bytes.
func (p *ReadonlyInternPool) EstimatedMemoryBytes() int64 {
	p.mu.RLock()
	defer p.mu.RUnlock()

	const (
		stringHeaderBytes = 16
		sliceHeaderBytes  = 24
		uint32Bytes       = 4
	)

	total := int64(cap(p.clientStrings))*stringHeaderBytes + int64(cap(p.serverStrings))*stringHeaderBytes
	for _, s := range p.clientStrings {
		total += int64(len(s))
	}
	for _, s := range p.serverStrings {
		total += int64(len(s))
	}
	total += int64(cap(p.fieldSets)) * sliceHeaderBytes
	for _, fs := range p.fieldSets {
		total += int64(cap(fs)) * uint32Bytes
	}
	total += p.flatStructs.EstimatedMemoryBytes()
	return total
}

// resolveFlatStructSpan locates the FlatStructStore span for structID in this pool.
func (p *ReadonlyInternPool) resolveFlatStructSpan(structID uint32) (flatStructSpan, bool) {
	fieldSetID, offset, count, ok := p.flatStructs.GetValueSpan(structID)
	if !ok {
		return flatStructSpan{}, false
	}
	return flatStructSpan{pool: p, store: p.flatStructs, fieldSetID: fieldSetID, offset: offset, count: count}, true
}

// ensureCapacity expands the slice if needed so that maxIndex is a valid index.
func ensureCapacity[T any](slice []T, maxIndex uint32) []T {
	required := int(maxIndex) + 1
	if required <= len(slice) {
		return slice
	}
	newCap := len(slice) * 2
	if newCap < required {
		newCap = required
	}
	newSlice := make([]T, newCap)
	copy(newSlice, slice)
	return newSlice
}
