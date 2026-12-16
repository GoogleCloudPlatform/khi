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

package k8saudit

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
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

// IPLeaseSnapshot represents a Kubernetes resource manifest observed at a timestamp for IP lease extraction.
type IPLeaseSnapshot struct {
	// Resource identifies the Kubernetes resource described by Body.
	Resource *ResourceIdentity
	// ObservedAt is the timestamp at which the manifest state was observed.
	ObservedAt time.Time
	// Body is the parsed manifest reader for Resource.
	Body *structured.NodeReader
}

// TouchResourceIPLeases extracts IP address leases from snapshot and records them into leaseHistory.
func TouchResourceIPLeases(ctx context.Context, leaseHistory IPLeaseHistory, snapshot IPLeaseSnapshot) {
	if snapshot.Resource == nil || snapshot.Body == nil || snapshot.Resource.Type() != Resource {
		return
	}
	switch {
	case snapshot.Resource.APIVersion == "core/v1" && snapshot.Resource.Kind == "pod":
		touchPodIPLeases(leaseHistory, snapshot)
	case snapshot.Resource.APIVersion == "discovery.k8s.io/v1" && snapshot.Resource.Kind == "endpointslice":
		touchEndpointSliceIPLeases(ctx, leaseHistory, snapshot)
	case snapshot.Resource.APIVersion == "core/v1" && snapshot.Resource.Kind == "node":
		touchNodeIPLeases(leaseHistory, snapshot)
	case snapshot.Resource.APIVersion == "core/v1" && snapshot.Resource.Kind == "service":
		touchLoadBalancerIngressIPLeases(leaseHistory, snapshot)
	case snapshot.Resource.APIVersion == "networking.k8s.io/v1" && snapshot.Resource.Kind == "ingress":
		touchLoadBalancerIngressIPLeases(leaseHistory, snapshot)
	case snapshot.Resource.APIVersion == "gateway.networking.k8s.io/v1" && snapshot.Resource.Kind == "gateway":
		touchGatewayIPLeases(leaseHistory, snapshot)
	case snapshot.Resource.APIVersion == "gateway.networking.k8s.io/v1beta1" && snapshot.Resource.Kind == "gateway":
		touchGatewayIPLeases(leaseHistory, snapshot)
	}
}

func touchPodIPLeases(leaseHistory IPLeaseHistory, snapshot IPLeaseSnapshot) {
	if snapshot.Body.ReadStringOrDefault(pathIPLeaseStatusPhase, "") != "Running" {
		return
	}
	ips := map[string]struct{}{}
	if podIPsReader, err := snapshot.Body.GetReader(pathIPLeaseStatusPodIPs); err == nil {
		for _, podIPReader := range podIPsReader.Children() {
			if ip, err := podIPReader.ReadString(pathIPLeaseIP); err == nil {
				ips[ip] = struct{}{}
			}
		}
	}
	if podMainIP, err := snapshot.Body.ReadString(pathIPLeaseStatusPodIP); err == nil {
		ips[podMainIP] = struct{}{}
	}
	for ip := range ips {
		leaseHistory.TouchResourceLease(ip, snapshot.ObservedAt, snapshot.Resource)
	}
}

func touchEndpointSliceIPLeases(ctx context.Context, leaseHistory IPLeaseHistory, snapshot IPLeaseSnapshot) {
	endpointsReader, err := snapshot.Body.GetReader(pathIPLeaseEndpoints)
	if err != nil {
		return
	}
	for _, endpointReader := range endpointsReader.Children() {
		touchSingleEndpointIPLeases(ctx, leaseHistory, snapshot.ObservedAt, endpointReader)
	}
}

func touchSingleEndpointIPLeases(ctx context.Context, leaseHistory IPLeaseHistory, observedAt time.Time, endpointReader structured.NodeReader) {
	addressesReader, err := endpointReader.GetReader(pathIPLeaseAddresses)
	if err != nil {
		return
	}
	var ips []string
	for _, addressValue := range addressesReader.Children() {
		if ip, err := addressValue.ReadString(structured.EmptyFieldPath); err == nil {
			ips = append(ips, ip)
		}
	}

	// The apiVersion field in targetRef is commonly omitted in EndpointSlice manifests, so infer it from kind.
	targetRefReader, err := endpointReader.GetReader(pathIPLeaseTargetRef)
	if err != nil {
		return
	}
	kind, err := targetRefReader.ReadString(pathIPLeaseKind)
	if err != nil {
		return
	}
	kind = strings.ToLower(kind)
	name, err := targetRefReader.ReadString(pathIPLeaseName)
	if err != nil {
		return
	}
	namespace, err := targetRefReader.ReadString(pathIPLeaseNamespace)
	if err != nil {
		return
	}
	for _, ip := range ips {
		if kind == "pod" {
			leaseHistory.TouchResourceLease(ip, observedAt, &ResourceIdentity{
				APIVersion: "core/v1",
				Kind:       "pod",
				Name:       name,
				Namespace:  namespace,
			})
			continue
		}
		slog.WarnContext(ctx, "unsupported kind for IP lease history discovery task", "kind", kind)
	}
}

func touchNodeIPLeases(leaseHistory IPLeaseHistory, snapshot IPLeaseSnapshot) {
	touchIPLeasesFromManifestList(leaseHistory, snapshot, pathIPLeaseStatusAddresses, func(entry structured.NodeReader) string {
		if entry.ReadStringOrDefault(pathIPLeaseAddressType, "") != "InternalIP" {
			return ""
		}
		return entry.ReadStringOrDefault(pathIPLeaseAddress, "")
	})
}

func touchLoadBalancerIngressIPLeases(leaseHistory IPLeaseHistory, snapshot IPLeaseSnapshot) {
	touchIPLeasesFromManifestList(leaseHistory, snapshot, pathIPLeaseStatusLBIngress, func(entry structured.NodeReader) string {
		return entry.ReadStringOrDefault(pathIPLeaseIP, "")
	})
}

func touchGatewayIPLeases(leaseHistory IPLeaseHistory, snapshot IPLeaseSnapshot) {
	touchIPLeasesFromManifestList(leaseHistory, snapshot, pathIPLeaseStatusAddresses, func(entry structured.NodeReader) string {
		addrType := entry.ReadStringOrDefault(pathIPLeaseAddressType, "")
		if addrType != "" && addrType != "IPAddress" {
			return ""
		}
		return entry.ReadStringOrDefault(pathIPLeaseAddressValue, "")
	})
}

func touchIPLeasesFromManifestList(
	leaseHistory IPLeaseHistory,
	snapshot IPLeaseSnapshot,
	listPath structured.FieldPath,
	extractIP func(entry structured.NodeReader) string,
) {
	listReader, err := snapshot.Body.GetReader(listPath)
	if err != nil {
		return
	}
	for _, entry := range listReader.Children() {
		if ip := strings.TrimSpace(extractIP(entry)); ip != "" {
			leaseHistory.TouchResourceLease(ip, snapshot.ObservedAt, snapshot.Resource)
		}
	}
}
