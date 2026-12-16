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

package k8saudit_impl

import (
	"context"
	"log/slog"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	pathIPLeaseStatusPhase     = structured.CompileFieldPath("status.phase")
	pathIPLeaseStatusPodIPs    = structured.CompileFieldPath("status.podIPs")
	pathIPLeaseIP              = structured.CompileFieldPath("ip")
	pathIPLeaseStatusPodIP     = structured.CompileFieldPath("status.podIP")
	pathIPLeaseEndpoints       = structured.CompileFieldPath("endpoints")
	pathIPLeaseAddresses       = structured.CompileFieldPath("addresses")
	pathIPLeaseTargetRef       = structured.CompileFieldPath("targetRef")
	pathIPLeaseKind            = structured.CompileFieldPath("kind")
	pathIPLeaseName            = structured.CompileFieldPath("name")
	pathIPLeaseNamespace       = structured.CompileFieldPath("namespace")
	pathIPLeaseStatusAddresses = structured.CompileFieldPath("status.addresses")
	pathIPLeaseAddressType     = structured.CompileFieldPath("type")
	pathIPLeaseAddress         = structured.CompileFieldPath("address")
	pathIPLeaseAddressValue    = structured.CompileFieldPath("value")
	pathIPLeaseStatusLBIngress = structured.CompileFieldPath("status.loadBalancer.ingress")
)

// ipLeaseHistoryInventoryTask merges IP lease histories discovered across tasks.
var ipLeaseHistoryInventoryTask = inspectiontaskbase.DefineInventoryTask(
	k8saudit.IPLeaseHistoryInventoryTaskID,
	k8saudit.TagIPLeaseHistoryDiscovery,
	func(results []k8saudit.IPLeaseHistory) (k8saudit.IPLeaseHistory, error) {
		return resourcelease.MergeResourceLeaseHistories(results...), nil
	},
)

// ipLeaseHistoryDiscoveryTask extracts IP lease history from pod, endpointslice, node, service, ingress, and gateway manifests in audit logs.
var ipLeaseHistoryDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
	k8saudit.IPLeaseHistoryDiscoveryTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[k8saudit.IPLeaseHistory] {
		resourceLogsInput := coretask.Use(b, k8saudit.ManifestGeneratorTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (k8saudit.IPLeaseHistory, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return nil, nil
			}
			resourceLogs := resourceLogsInput.Get(ctx)
			leaseHistory := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
			for _, group := range resourceLogs {
				if group.Resource.Type() != k8saudit.Resource {
					continue
				}
				switch {
				case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "pod":
					processPodResource(group, leaseHistory)
				case group.Resource.APIVersion == "discovery.k8s.io/v1" && group.Resource.Kind == "endpointslice":
					processEndpointSliceResource(ctx, group, leaseHistory)
				case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "node":
					processNodeResource(group, leaseHistory)
				case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "service":
					processLoadBalancerIngressIPs(group, leaseHistory)
				case group.Resource.APIVersion == "networking.k8s.io/v1" && group.Resource.Kind == "ingress":
					processLoadBalancerIngressIPs(group, leaseHistory)
				case group.Resource.APIVersion == "gateway.networking.k8s.io/v1" && group.Resource.Kind == "gateway":
					processGatewayAddresses(group, leaseHistory)
				case group.Resource.APIVersion == "gateway.networking.k8s.io/v1beta1" && group.Resource.Kind == "gateway":
					processGatewayAddresses(group, leaseHistory)
				}
			}
			return leaseHistory, nil
		}
	},
	coretask.ProvidesTag(k8saudit.TagIPLeaseHistoryDiscovery),
	coretask.WithFeatureGate(k8saudit.K8sAuditLogParserTailRef),
)

func processPodResource(group *k8saudit.ResourceManifestLogGroup, leaseHistory k8saudit.IPLeaseHistory) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		if l.ResourceBodyReader.ReadStringOrDefault(pathIPLeaseStatusPhase, "") != "Running" {
			continue
		}
		ips := map[string]struct{}{}
		podIPsReader, err := l.ResourceBodyReader.GetReader(pathIPLeaseStatusPodIPs)
		if err == nil {
			for _, podIPReader := range podIPsReader.Children() {
				ip, err := podIPReader.ReadString(pathIPLeaseIP)
				if err != nil {
					continue
				}
				ips[ip] = struct{}{}
			}
		}
		podMainIP, err := l.ResourceBodyReader.ReadString(pathIPLeaseStatusPodIP)
		if err == nil {
			ips[podMainIP] = struct{}{}
		}
		for ip := range ips {
			leaseHistory.TouchResourceLease(ip, l.Log.Timestamp, group.Resource)
		}
	}
}

func processEndpointSliceResource(ctx context.Context, group *k8saudit.ResourceManifestLogGroup, leaseHistory k8saudit.IPLeaseHistory) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		endpointsReader, err := l.ResourceBodyReader.GetReader(pathIPLeaseEndpoints)
		if err != nil {
			continue
		}
		for _, endpointReader := range endpointsReader.Children() {
			ips := []string{}
			addressesReader, err := endpointReader.GetReader(pathIPLeaseAddresses)
			if err != nil {
				continue
			}
			for _, addressValue := range addressesReader.Children() {
				ip, err := addressValue.ReadString(structured.EmptyFieldPath)
				if err != nil {
					continue
				}
				ips = append(ips, ip)
			}

			// The apiVersion field in targetRef seems to be missing in endpoint manifest for most of the cases.
			// Current implementation infers the apiVersion from its kind.

			targetRefReader, err := endpointReader.GetReader(pathIPLeaseTargetRef)
			if err != nil {
				continue
			}
			kind, err := targetRefReader.ReadString(pathIPLeaseKind)
			if err != nil {
				continue
			}
			kind = strings.ToLower(kind)
			name, err := targetRefReader.ReadString(pathIPLeaseName)
			if err != nil {
				continue
			}
			namespace, err := targetRefReader.ReadString(pathIPLeaseNamespace)
			if err != nil {
				continue
			}
			for _, ip := range ips {
				switch kind {
				case "pod":
					leaseHistory.TouchResourceLease(ip, l.Log.Timestamp, &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       name,
						Namespace:  namespace,
					})
				default:
					slog.WarnContext(ctx, "unsupported kind for IP lease history discovery task", "kind", kind)
				}
			}
		}
	}
}

func processNodeResource(group *k8saudit.ResourceManifestLogGroup, leaseHistory k8saudit.IPLeaseHistory) {
	touchLeasesFromManifestList(group, leaseHistory, pathIPLeaseStatusAddresses, func(entry structured.NodeReader) string {
		if entry.ReadStringOrDefault(pathIPLeaseAddressType, "") != "InternalIP" {
			return ""
		}
		return entry.ReadStringOrDefault(pathIPLeaseAddress, "")
	})
}

func processLoadBalancerIngressIPs(group *k8saudit.ResourceManifestLogGroup, leaseHistory k8saudit.IPLeaseHistory) {
	touchLeasesFromManifestList(group, leaseHistory, pathIPLeaseStatusLBIngress, func(entry structured.NodeReader) string {
		return entry.ReadStringOrDefault(pathIPLeaseIP, "")
	})
}

func processGatewayAddresses(group *k8saudit.ResourceManifestLogGroup, leaseHistory k8saudit.IPLeaseHistory) {
	touchLeasesFromManifestList(group, leaseHistory, pathIPLeaseStatusAddresses, func(entry structured.NodeReader) string {
		addrType := entry.ReadStringOrDefault(pathIPLeaseAddressType, "")
		if addrType != "" && addrType != "IPAddress" {
			return ""
		}
		return entry.ReadStringOrDefault(pathIPLeaseAddressValue, "")
	})
}

func touchLeasesFromManifestList(
	group *k8saudit.ResourceManifestLogGroup,
	leaseHistory k8saudit.IPLeaseHistory,
	listPath structured.FieldPath,
	extractIP func(entry structured.NodeReader) string,
) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		listReader, err := l.ResourceBodyReader.GetReader(listPath)
		if err != nil {
			continue
		}
		for _, entry := range listReader.Children() {
			ip := strings.TrimSpace(extractIP(entry))
			if ip == "" {
				continue
			}
			leaseHistory.TouchResourceLease(ip, l.Log.Timestamp, group.Resource)
		}
	}
}
