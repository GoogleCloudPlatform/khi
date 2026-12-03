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

// Package taskid defines task identifiers, references, and dependency edge descriptors for the task DAG.
//
// Tasks use a dual-ID model consisting of a TaskImplementationID and a TaskReference.
// A TaskImplementationID is formatted as "ReferenceID#ImplementationHash", where ReferenceID
// identifies the task contract and ImplementationHash identifies a specific implementation
// (for example, "foo.bar#qux" and "foo.bar#baz" share ReferenceID "foo.bar" and produce the same result type).
// A TaskReference consists of only the ReferenceID without an implementation hash suffix,
// allowing tasks to depend on a contract whose concrete implementation varies by context.
//
// The package also provides DependencyDescriptor, DependencyScope, EdgeCardinality, and TaskEdge
// to describe point-to-point and fan-in dependencies during task graph resolution.
package taskid

import (
	"fmt"
	"reflect"
	"strings"
)

var (
	_ TaskReference[any]          = (*taskReferenceImpl[any])(nil)
	_ PointToPointDescriptor      = (*taskReferenceImpl[any])(nil)
	_ TaskImplementationID[any]   = (*taskImplementationIDImpl[any])(nil)
	_ UntypedTaskImplementationID = (*taskImplementationIDImpl[any])(nil)
)

// UntypedTaskReference defines the interface for task references without type information.
// This allows the task system to handle references generically when exact types are not needed.
type UntypedTaskReference interface {
	PointToPointDescriptor
	// String returns the string representation of the reference ID.
	String() string
	// ReferenceIDString returns the reference ID portion without any implementation hash.
	ReferenceIDString() string
	// isTaskReference is a marker to prevent TaskImplementationID implementing this interface.
	isTaskReference() bool
}

// TaskReference defines a typed reference to a task that produces a specific result type.
// The type parameter ensures that dependencies between tasks maintain type safety.
type TaskReference[TaskResult any] interface {
	UntypedTaskReference
	// GetZeroValue returns a zero value of the TaskResult type.
	// This is used to maintain type safety by ensuring TaskReference[A] and TaskReference[B]
	// are considered different types when A and B are different.
	GetZeroValue() TaskResult
	// Ref returns a new TaskReference with the specified dependency options applied.
	Ref(opts ...ReferenceOption) TaskReference[TaskResult]
}

// UntypedTaskImplementationID defines the interface for task implementation IDs without type information.
// This allows the task system to handle task IDs generically when exact types are not needed.
type UntypedTaskImplementationID interface {
	// String returns the full string representation of the task implementation ID (ReferenceID#ImplementationHash).
	String() string
	// ReferenceIDString returns only the reference ID portion without the implementation hash.
	ReferenceIDString() string
	// GetUntypedReference returns the reference ID associated with this implementation ID.
	GetUntypedReference() UntypedTaskReference
}

// TaskImplementationID defines a typed implementation ID for a task that produces a specific result type.
// The type parameter ensures that implementations maintain type safety with their references.
type TaskImplementationID[TaskResult any] interface {
	UntypedTaskImplementationID
	// Ref returns the typed reference associated with this implementation ID with opts applied.
	Ref(opts ...ReferenceOption) TaskReference[TaskResult]
}

// taskReferenceImpl implements the TaskReference interface for a specific result type.
type taskReferenceImpl[TaskResult any] struct {
	id     string
	config DependencyConfig
}

// taskImplementationIDImpl implements the TaskImplementationID interface for a specific result type.
type taskImplementationIDImpl[TaskResult any] struct {
	referenceID        string
	implementationHash string
}

// NewTaskReference creates a new TaskReference with the specified ID and applies opts.
// This function is used to create references to tasks that can be used in dependencies.
// It panics if id contains '#', which is reserved as the delimiter for an implementation hash.
// Typically used to define the interface of a task that other tasks can depend on.
func NewTaskReference[TaskResult any](id string, opts ...ReferenceOption) TaskReference[TaskResult] {
	if strings.Contains(id, "#") {
		panic(fmt.Sprintf("reference id %s is invalid. It cannot contain '#' in reference ID\nThis is likely a bug in the KHI task implementation or an incorrect ID was provided in the taskid definition.\nPlease report a bug at https://github.com/GoogleCloudPlatform/khi/issues", id))
	}
	cfg := NewDefaultPointToPointConfig()
	for _, opt := range opts {
		ApplyReferenceOption(&cfg, opt)
	}
	return taskReferenceImpl[TaskResult]{id: id, config: cfg}
}

// NewDefaultImplementationID creates a new TaskImplementationID with the "default" implementation hash.
// This is a convenience function for creating standard task implementations.
// It panics if id contains '#', because this function appends "#default" to form the full implementation ID.
// Typically used when there is only one common implementation of a task reference.
func NewDefaultImplementationID[TaskResult any](id string) TaskImplementationID[TaskResult] {
	if strings.Contains(id, "#") {
		panic(fmt.Sprintf("task id %s is invalid. It cannot contain '#' in NewDefaultImplementationID. Use NewImplementationID instead to use a custom implementation hash.\nThis is likely a bug in the KHI task implementation or an incorrect ID was provided in the taskid definition.\nPlease report a bug at https://github.com/GoogleCloudPlatform/khi/issues", id))
	}
	return taskImplementationIDImpl[TaskResult]{referenceID: id, implementationHash: "default"}
}

// NewImplementationID creates a new TaskImplementationID with a custom implementation hash.
// It panics if implementationHash contains '#', which is reserved as the delimiter after the reference ID.
// The implementation hash distinguishes between different implementations that produce the same type of result.
// For example, a log parser task could have different implementations for different log formats,
// but all implementations would share the same TaskReference.
func NewImplementationID[TaskResult any](baseReference TaskReference[TaskResult], implementationHash string) TaskImplementationID[TaskResult] {
	if strings.Contains(implementationHash, "#") {
		panic(fmt.Sprintf("implementation hash %s is invalid. It cannot contain '#' in NewImplementationID.\nThis is likely a bug in the KHI task implementation or an incorrect ID was provided in the taskid definition.\nPlease report a bug at https://github.com/GoogleCloudPlatform/khi/issues", implementationHash))
	}
	return taskImplementationIDImpl[TaskResult]{referenceID: baseReference.String(), implementationHash: implementationHash}
}

// DescriptorCardinality returns whether this dependency is point-to-point or fan-in.
func (t taskReferenceImpl[TaskResult]) DescriptorCardinality() EdgeCardinality {
	return t.config.Cardinality
}

// DescriptorScope returns the effective dependency resolution scope.
func (t taskReferenceImpl[TaskResult]) DescriptorScope() DependencyScope {
	return t.config.Scope
}

// ResultType returns the reflection Type for the expected result type of this dependency.
func (t taskReferenceImpl[TaskResult]) ResultType() reflect.Type {
	return reflect.TypeFor[TaskResult]()
}

// ReferenceID returns the target task's reference ID without any implementation hash.
func (t taskReferenceImpl[TaskResult]) ReferenceID() string {
	return t.id
}

// String returns the string representation of the reference ID.
func (t taskReferenceImpl[TaskResult]) String() string {
	return t.id
}

// GetZeroValue returns a zero value of the TaskResult type.
// This is used to distinguish between TaskReference[A] and TaskReference[B] at the type level.
func (t taskReferenceImpl[TaskResult]) GetZeroValue() TaskResult {
	var zero TaskResult
	return zero
}

// Ref returns a new TaskReference with the specified dependency options applied.
func (t taskReferenceImpl[TaskResult]) Ref(opts ...ReferenceOption) TaskReference[TaskResult] {
	cfg := t.config
	for _, opt := range opts {
		ApplyReferenceOption(&cfg, opt)
	}
	return taskReferenceImpl[TaskResult]{id: t.id, config: cfg}
}

// ReferenceIDString returns the reference ID portion of the task reference.
// For taskReferenceImpl, this is the same as String().
func (t taskReferenceImpl[TaskResult]) ReferenceIDString() string {
	return t.String()
}

func (t taskReferenceImpl[TaskResult]) isTaskReference() bool {
	return true
}

// String returns the full string representation of the implementation ID in the format "ReferenceID#ImplementationHash".
func (t taskImplementationIDImpl[TaskResult]) String() string {
	return t.referenceID + "#" + t.implementationHash
}

// Ref returns a TaskReference associated with this implementation ID with opts applied.
// This allows accessing the reference from the implementation, enabling type-safe dependencies.
func (t taskImplementationIDImpl[TaskResult]) Ref(opts ...ReferenceOption) TaskReference[TaskResult] {
	return NewTaskReference[TaskResult](t.referenceID, opts...)
}

// ReferenceIDString returns only the reference ID portion of the implementation ID, without the hash.
func (t taskImplementationIDImpl[TaskResult]) ReferenceIDString() string {
	return t.referenceID
}

// GetUntypedReference returns the reference ID associated with this implementation ID as an UntypedTaskReference.
// This allows working with references without knowledge of their specific result types.
func (t taskImplementationIDImpl[TaskResult]) GetUntypedReference() UntypedTaskReference {
	return t.Ref()
}
