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

package gcpcommon

import (
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
)

// The following block defines the registered timeline style RevisionStates.
// These are registered as package-level variables so they are initialized immediately
// when this package is imported.
var (
	// RevisionStateOperationStarted represents a GCP long-running operation that has started and is in progress.
	RevisionStateOperationStarted = style.MustRegisterRevisionState(
		"Processing operation",
		"change_circle",
		"The GCP API long-running operation is currently in progress.",
		style.Color{R: 0.012, G: 0.671, B: 0.012, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL,
	)
	// RevisionStateOperationSucceed represents a GCP long-running operation that completed successfully.
	RevisionStateOperationSucceed = style.MustRegisterRevisionState(
		"Operation succeeded",
		"check_circle",
		"The GCP API long-running operation has completed successfully.",
		style.Color{R: 0.812, G: 0.812, B: 0.812, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_DELETED,
	)
	// RevisionStateOperationFailed represents a GCP long-running operation that terminated with an error.
	RevisionStateOperationFailed = style.MustRegisterRevisionState(
		"Operation failed",
		"error",
		"The GCP API long-running operation has failed.",
		style.Color{R: 1.000, G: 0.000, B: 0.000, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_DELETED,
	)
	// RevisionStateOperationStartedLogNotFound represents a GCP operation whose start log was missing from the query window.
	RevisionStateOperationStartedLogNotFound = style.MustRegisterRevisionState(
		"Operation started, but starting log not found",
		"unknown_document",
		"The operation was started, but the starting log entry was not found in the selected time range. Try adjusting the time range.",
		style.Color{R: 0.012, G: 0.671, B: 0.012, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_PARTIAL_INFO,
	)
	// RevisionStateGCPResourceProvisioning represents a Google Cloud resource being provisioned.
	RevisionStateGCPResourceProvisioning = style.MustRegisterRevisionState(
		"GCP resource is being provisioned",
		"deployed_code_history",
		"The Google Cloud resource is currently being provisioned.",
		style.MustForceConvertSRGBHex("#6666ff"),
		pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL,
	)
	// RevisionStateGCPResourceExisting represents an active Google Cloud resource.
	RevisionStateGCPResourceExisting = style.MustRegisterRevisionState(
		"GCP resource exists",
		"deployed_code",
		"The Google Cloud resource exists and is active.",
		style.Color{R: 0.0, G: 0.0, B: 1.0, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL,
	)
	// RevisionStateGCPResourceDeleting represents a Google Cloud resource undergoing deletion.
	RevisionStateGCPResourceDeleting = style.MustRegisterRevisionState(
		"GCP resource is being deleted",
		"auto_delete",
		"The Google Cloud resource is undergoing deletion.",
		style.Color{R: 0.8, G: 0.33333334, B: 0.0, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL,
	)
	// RevisionStateGCPResourceDeleted represents a deleted Google Cloud resource.
	RevisionStateGCPResourceDeleted = style.MustRegisterRevisionState(
		"GCP resource is deleted",
		"delete_forever",
		"The Google Cloud resource has been deleted.",
		style.Color{R: 0.8, G: 0.0, B: 0.0, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_DELETED,
	)
	// RevisionStateGCPResourceProvisioningLogNotFound represents a provisioning Google Cloud resource whose starting log was not found.
	RevisionStateGCPResourceProvisioningLogNotFound = style.MustRegisterRevisionState(
		"GCP resource is being provisioned, but starting log not found",
		"deployed_code_history",
		"The Google Cloud resource provisioning was started, but the starting log entry was not found in the selected time range.",
		style.MustForceConvertSRGBHex("#6666ff"),
		pb.RevisionStateStyle_REVISION_STATE_STYLE_PARTIAL_INFO,
	)
	// RevisionStateGCPResourceExistingLogNotFound represents an existing Google Cloud resource whose creation log was not found.
	RevisionStateGCPResourceExistingLogNotFound = style.MustRegisterRevisionState(
		"GCP resource exists, but creation log not found",
		"deployed_code",
		"The Google Cloud resource exists, but the creation log entry was not found in the selected time range.",
		style.Color{R: 0.0, G: 0.0, B: 1.0, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_PARTIAL_INFO,
	)
	// RevisionStateGCPResourceDeletingLogNotFound represents a deleting Google Cloud resource whose deletion starting log was not found.
	RevisionStateGCPResourceDeletingLogNotFound = style.MustRegisterRevisionState(
		"GCP resource is being deleted, but starting log not found",
		"auto_delete",
		"The Google Cloud resource deletion was in progress, but the deletion starting log entry was not found in the selected time range.",
		style.Color{R: 0.8, G: 0.33333334, B: 0.0, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_PARTIAL_INFO,
	)
	// RevisionStateGCPResourceExistingFromCAI represents an active Google Cloud resource snapshot discovered via Cloud Asset Inventory.
	RevisionStateGCPResourceExistingFromCAI = style.MustRegisterRevisionState(
		"GCP resource snapshot (Asset Inventory)",
		"deployed_code",
		"The Google Cloud resource existed at the beginning of the inspection time range, discovered via Cloud Asset Inventory.",
		style.Color{R: 0.35, G: 0.55, B: 0.95, A: 1.0},
		pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL,
	)
)
