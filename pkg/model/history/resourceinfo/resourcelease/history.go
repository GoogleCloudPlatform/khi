// Copyright 2024 Google LLC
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

package resourcelease

import (
	"errors"
	"slices"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common"
)

// NoResourceFound indicates that the resource identifier could not be found.
var NoResourceFound = errors.New("no resource identifier found")

// NoResourceLeaseHolderFoundAtTheTime indicates that the resource was found, but no holder existed at the given time.
var NoResourceLeaseHolderFoundAtTheTime = errors.New("no resource holder at the time")

// LeaseHolder represents an entity capable of holding a lease on a resource.
type LeaseHolder interface {
	// Equals reports whether this lease holder matches the given holder.
	Equals(holder LeaseHolder) bool
}

// ResourceLeaseHistory is a common structure for memorizing resources used in the cluster.
// This is used for tracking associations such as IPs on a Pod or load balancer names on an Ingress.
type ResourceLeaseHistory[H LeaseHolder] struct {
	leaseHolders *common.ShardingMap[[]*lease[H]]
}

type lease[H LeaseHolder] struct {
	// StartAt records the timestamp when Holder began holding the lease.
	StartAt time.Time
	// Holder identifies the entity holding the lease starting at StartAt.
	Holder H
}

// NewResourceLeaseHistory creates a new empty ResourceLeaseHistory.
func NewResourceLeaseHistory[H LeaseHolder]() *ResourceLeaseHistory[H] {
	return &ResourceLeaseHistory[H]{
		leaseHolders: common.NewShardingMap[[]*lease[H]](common.NewSuffixShardingProvider(128, 4)),
	}
}

// MergeResourceLeaseHistories merges multiple ResourceLeaseHistory instances into one.
func MergeResourceLeaseHistories[H LeaseHolder](histories ...*ResourceLeaseHistory[H]) *ResourceLeaseHistory[H] {
	leasesByID := map[string][]*lease[H]{}
	for _, h := range histories {
		if h == nil {
			continue
		}
		for _, identifier := range h.GetAllIdentifiers() {
			leasesByID[identifier] = appendResourceLeases(leasesByID[identifier], h, identifier)
		}
	}

	history := NewResourceLeaseHistory[H]()
	for identifier, leases := range leasesByID {
		slices.SortStableFunc(leases, func(a, b *lease[H]) int {
			return a.StartAt.Compare(b.StartAt)
		})
		for _, entry := range leases {
			history.TouchResourceLease(identifier, entry.StartAt, entry.Holder)
		}
	}
	return history
}

// TouchResourceLease records that holder held the lease on resourceIdentifier at holdsAtLeastAt.
func (r *ResourceLeaseHistory[H]) TouchResourceLease(resourceIdentifier string, holdsAtLeastAt time.Time, holder H) {
	leaseHolderMap := r.leaseHolders.AcquireShard(resourceIdentifier)
	defer r.leaseHolders.ReleaseShard(resourceIdentifier)
	lastLease, index, err := r.getResourceLeaseHolderAtWithIndex(leaseHolderMap, resourceIdentifier, holdsAtLeastAt)
	newLease := &lease[H]{
		Holder:  holder,
		StartAt: holdsAtLeastAt,
	}
	if errors.Is(err, NoResourceFound) {
		leaseHolderMap[resourceIdentifier] = []*lease[H]{
			newLease,
		}
		return
	}
	if errors.Is(err, NoResourceLeaseHolderFoundAtTheTime) {
		leaseHolderMap[resourceIdentifier] = insertLease(leaseHolderMap[resourceIdentifier], 0, newLease)
		return
	}
	if holder.Equals(lastLease.Holder) {
		return
	}
	previous := leaseHolderMap[resourceIdentifier]
	if len(previous)-1 == index {
		leaseHolderMap[resourceIdentifier] = append(previous, newLease)
		return
	}
	leaseHolderMap[resourceIdentifier] = insertLease(previous, index+1, newLease)
}

// GetResourceLeaseHolderAt returns the lease entry active for resourceIdentifier at the given time.
func (r *ResourceLeaseHistory[H]) GetResourceLeaseHolderAt(resourceIdentifier string, time time.Time) (*lease[H], error) {
	leaseHolderMap := r.leaseHolders.AcquireShardReadonly(resourceIdentifier)
	defer r.leaseHolders.ReleaseShardReadonly(resourceIdentifier)
	entry, _, err := r.getResourceLeaseHolderAtWithIndex(leaseHolderMap, resourceIdentifier, time)
	return entry, err
}

// GetAllIdentifiers returns all resource identifiers tracked in the history.
func (r *ResourceLeaseHistory[H]) GetAllIdentifiers() []string {
	return r.leaseHolders.AllKeys()
}

func (r *ResourceLeaseHistory[H]) getResourceLeaseHolderAtWithIndex(leaseHolderMap map[string][]*lease[H], resourceIdentifier string, at time.Time) (*lease[H], int, error) {
	leases, found := leaseHolderMap[resourceIdentifier]
	if !found {
		return nil, 0, NoResourceFound
	}
	lastIndex := len(leases) - 1
	if !at.Before(leases[lastIndex].StartAt) {
		return leases[lastIndex], lastIndex, nil
	}
	if at.Before(leases[0].StartAt) {
		return nil, 0, NoResourceLeaseHolderFoundAtTheTime
	}
	low := 0
	high := lastIndex
	for high-low > 1 {
		mid := low + (high-low)/2
		if !at.Before(leases[mid].StartAt) {
			low = mid
		} else {
			high = mid
		}
	}
	return leases[low], low, nil
}

func insertLease[H LeaseHolder](leases []*lease[H], insertIndex int, newLease *lease[H]) []*lease[H] {
	tail := leases[insertIndex:]
	if len(tail) > 0 && newLease.Holder.Equals(tail[0].Holder) {
		tail = tail[1:]
	}
	// Allocate a new slice without mutating existing *lease[H] entries because concurrent readers may still hold them.
	updated := make([]*lease[H], 0, insertIndex+1+len(tail))
	updated = append(updated, leases[:insertIndex]...)
	updated = append(updated, newLease)
	updated = append(updated, tail...)
	return updated
}

func appendResourceLeases[H LeaseHolder](dst []*lease[H], src *ResourceLeaseHistory[H], resourceIdentifier string) []*lease[H] {
	shard := src.leaseHolders.AcquireShardReadonly(resourceIdentifier)
	defer src.leaseHolders.ReleaseShardReadonly(resourceIdentifier)
	return append(dst, shard[resourceIdentifier]...)
}
