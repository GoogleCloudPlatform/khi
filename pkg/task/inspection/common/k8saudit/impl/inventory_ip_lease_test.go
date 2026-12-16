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
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func TestIPLeaseHistoryDiscoveryTassk(t *testing.T) {
	testTime := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	testCases := []struct {
		desc            string
		inputResource   *k8saudit.ResourceIdentity
		inputManifest   string
		wantIdentifiers []struct {
			ip       string
			resource *k8saudit.ResourceIdentity
		}
	}{
		{
			desc: "standard pod input",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "core/v1",
				Kind:       "pod",
				Name:       "test-pod",
				Namespace:  "test-namespace",
			},
			inputManifest: `apiVersion: v1
kind: Pod
metadata:
  name: test-pod
  namespace: test-namespace
status:
  phase: Running
  podIP: 10.0.0.1`,
			wantIdentifiers: []struct {
				ip       string
				resource *k8saudit.ResourceIdentity
			}{
				{
					ip: "10.0.0.1",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod",
						Namespace:  "test-namespace",
					},
				},
			},
		},
		{
			desc: "a pod with multiple podIPs",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "core/v1",
				Kind:       "pod",
				Name:       "test-pod",
				Namespace:  "test-namespace",
			},
			inputManifest: `apiVersion: v1
kind: Pod
metadata:
  name: test-pod
  namespace: test-namespace
status:
  phase: Running
  podIP: 10.0.0.1
  podIPs:
    - ip: 10.0.0.2
    - ip: 10.0.0.3
`,
			wantIdentifiers: []struct {
				ip       string
				resource *k8saudit.ResourceIdentity
			}{
				{
					ip: "10.0.0.1",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod",
						Namespace:  "test-namespace",
					},
				},
				{
					ip: "10.0.0.2",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod",
						Namespace:  "test-namespace",
					},
				},
				{
					ip: "10.0.0.3",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod",
						Namespace:  "test-namespace",
					},
				},
			},
		},
		{
			desc: "a standard endpoint slice",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "discovery.k8s.io/v1",
				Kind:       "endpointslice",
				Name:       "test-endpointslice",
				Namespace:  "test-namespace",
			},
			inputManifest: `apiVersion: discovery.k8s.io/v1
kind: EndpointSlice
metadata:
  name: test-endpointslice
  namespace: test-namespace
endpoints:
  - addresses:
    - 10.0.0.1
    - 10.0.0.2
    targetRef:
      kind: Pod
      name: test-pod
      namespace: test-namespace
  - addresses:
    - 10.0.0.3
    targetRef:
      kind: Pod
      name: test-pod2
      namespace: test-namespace`,
			wantIdentifiers: []struct {
				ip       string
				resource *k8saudit.ResourceIdentity
			}{
				{
					ip: "10.0.0.1",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod",
						Namespace:  "test-namespace",
					},
				},
				{
					ip: "10.0.0.2",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod",
						Namespace:  "test-namespace",
					},
				},
				{
					ip: "10.0.0.3",
					resource: &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "pod",
						Name:       "test-pod2",
						Namespace:  "test-namespace",
					},
				},
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.desc, func(t *testing.T) {
			l := testlog.NewMockLog(testTime)
			yamlNode, err := structured.FromYAML(test.inputManifest)
			if err != nil {
				t.Fatal(err)
			}

			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			input := k8saudit.ResourceManifestLogGroupMap{}
			input["test"] = &k8saudit.ResourceManifestLogGroup{
				Resource: test.inputResource,
				Logs: []*k8saudit.ResourceManifestLog{
					{
						Log:                l,
						ResourceBodyReader: structured.NewNodeReader(yamlNode),
					},
				},
			}
			got, _, err := inspectiontest.Run(t, ctx, ipLeaseHistoryDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), input),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			for i, wantIdentifier := range test.wantIdentifiers {
				result, err := got.GetResourceLeaseHolderAt(wantIdentifier.ip, testTime)
				if err != nil {
					t.Fatalf("GetResourceLeaseHolderAt failed: %v", err)
				}
				if diff := cmp.Diff(wantIdentifier.resource, result.Holder); diff != "" {
					t.Errorf("GetResourceLeaseHolderAt returned unexpected diff (-want +got) at %d th identifier:\n%s", i, diff)
				}
			}
		})
	}
}

func TestIPLeaseHistoryDiscoveryTask_Node(t *testing.T) {
	testTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	nodeResource := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "node",
		Name:       "test-node-1",
	}

	testCases := []struct {
		desc          string
		inputResource *k8saudit.ResourceIdentity
		manifests     []string
		wantLeasedIPs []string
	}{
		// Single IPv4 InternalIP on a core/v1 Node records a lease for that IP.
		{
			desc:          "single IPv4 InternalIP node manifest",
			inputResource: nodeResource,
			manifests: []string{`apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: InternalIP
      address: 10.0.0.1
`},
			wantLeasedIPs: []string{"10.0.0.1"},
		},
		// Dual-stack IPv4 and IPv6 InternalIP entries on a Node record leases for both addresses.
		{
			desc:          "dual-stack IPv4 and IPv6 InternalIP node manifest",
			inputResource: nodeResource,
			manifests: []string{`apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: InternalIP
      address: 10.0.0.1
    - type: InternalIP
      address: fd00::1
`},
			wantLeasedIPs: []string{"10.0.0.1", "fd00::1"},
		},
		// Node skips an earlier manifest without status.addresses and ignores Hostname, ExternalIP, and empty InternalIP entries while leasing valid InternalIP.
		{
			desc:          "ignores Hostname, ExternalIP, and empty InternalIP entries",
			inputResource: nodeResource,
			manifests: []string{
				`apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status: {}
`,
				`apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: Hostname
      address: test-node-1
    - type: ExternalIP
      address: 203.0.113.10
    - type: InternalIP
      address: ""
    - type: InternalIP
      address: 10.10.0.5
`,
			},
			wantLeasedIPs: []string{"10.10.0.5"},
		},
		// Node manifest log with a nil ResourceBodyReader is skipped gracefully without error.
		{
			desc:          "nil ResourceBodyReader",
			inputResource: nodeResource,
			manifests:     []string{""},
		},
		// Non-core/v1 resource with kind node is ignored and records no leases.
		{
			desc: "non-core/v1 node resource is ignored",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "custom.example.com/v1",
				Kind:       "node",
				Name:       "test-node-1",
			},
			manifests: []string{`apiVersion: custom.example.com/v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: InternalIP
      address: 10.0.0.99
`},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			logs := make([]*k8saudit.ResourceManifestLog, 0, len(tc.manifests))
			for _, rawYAML := range tc.manifests {
				var bodyReader *structured.NodeReader
				if rawYAML != "" {
					yamlNode, err := structured.FromYAML(rawYAML)
					if err != nil {
						t.Fatalf("structured.FromYAML() failed: %v", err)
					}
					bodyReader = structured.NewNodeReader(yamlNode)
				}
				logs = append(logs, &k8saudit.ResourceManifestLog{
					Log:                testlog.NewMockLog(testTime),
					ResourceBodyReader: bodyReader,
				})
			}
			input := k8saudit.ResourceManifestLogGroupMap{
				"resource": {Resource: tc.inputResource, Logs: logs},
			}

			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, ipLeaseHistoryDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), input),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(
				tc.wantLeasedIPs,
				got.GetAllIdentifiers(),
				cmpopts.SortSlices(func(a, b string) bool { return a < b }),
				cmpopts.EquateEmpty(),
			); diff != "" {
				t.Errorf("GetAllIdentifiers() diff (-want +got):\n%s", diff)
			}
			for _, ip := range tc.wantLeasedIPs {
				lease, err := got.GetResourceLeaseHolderAt(ip, testTime)
				if err != nil {
					t.Fatalf("GetResourceLeaseHolderAt(%q) unexpected error: %v", ip, err)
				}
				if diff := cmp.Diff(tc.inputResource, lease.Holder); diff != "" {
					t.Errorf("GetResourceLeaseHolderAt(%q) holder diff (-want +got):\n%s", ip, diff)
				}
			}
		})
	}
}

func TestIPLeaseHistoryDiscoveryTask_LoadBalancerVIP(t *testing.T) {
	testTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	serviceResource := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "service",
		Namespace:  "default",
		Name:       "my-service",
	}
	ingressResource := &k8saudit.ResourceIdentity{
		APIVersion: "networking.k8s.io/v1",
		Kind:       "ingress",
		Namespace:  "default",
		Name:       "my-ingress",
	}
	gatewayV1Resource := &k8saudit.ResourceIdentity{
		APIVersion: "gateway.networking.k8s.io/v1",
		Kind:       "gateway",
		Namespace:  "app-ns",
		Name:       "my-gateway",
	}
	gatewayV1Beta1Resource := &k8saudit.ResourceIdentity{
		APIVersion: "gateway.networking.k8s.io/v1beta1",
		Kind:       "gateway",
		Namespace:  "app-ns",
		Name:       "my-gateway-beta",
	}

	testCases := []struct {
		desc          string
		inputResource *k8saudit.ResourceIdentity
		manifests     []string
		wantLeasedIPs []string
	}{
		// Core v1 Service skips a nil body and an earlier manifest without loadBalancer status, leasing non-empty trimmed IPs while ignoring blank or hostname-only entries.
		{
			desc:          "core/v1 service loadBalancer ingress IPs",
			inputResource: serviceResource,
			manifests: []string{
				"",
				`apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
status: {}
`,
				`apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
status:
  loadBalancer:
    ingress:
      - ip: " 198.51.100.1 "
      - ip: 203.0.113.5
      - ip: ""
      - ip: "   "
      - hostname: lb.example.com
`,
			},
			wantLeasedIPs: []string{"198.51.100.1", "203.0.113.5"},
		},
		// Non-core/v1 resource with kind service is ignored and records no VIP leases.
		{
			desc: "non-core/v1 service is ignored",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "custom.example.com/v1",
				Kind:       "service",
				Namespace:  "default",
				Name:       "custom-service",
			},
			manifests: []string{`apiVersion: custom.example.com/v1
kind: Service
metadata:
  name: custom-service
  namespace: default
status:
  loadBalancer:
    ingress:
      - ip: 198.51.100.9
`},
		},
		// Ingress status.loadBalancer.ingress entries lease valid IPs and ignore empty or whitespace-only values.
		{
			desc:          "networking.k8s.io/v1 ingress loadBalancer ingress IPs",
			inputResource: ingressResource,
			manifests: []string{`apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
status:
  loadBalancer:
    ingress:
      - ip: 203.0.113.10
      - ip: "  "
      - ip: ""
`},
			wantLeasedIPs: []string{"203.0.113.10"},
		},
		// Non-networking.k8s.io/v1 resource with kind ingress is ignored and records no VIP leases.
		{
			desc: "non-networking.k8s.io/v1 ingress is ignored",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "custom.example.com/v1",
				Kind:       "ingress",
				Namespace:  "default",
				Name:       "custom-ingress",
			},
			manifests: []string{`apiVersion: custom.example.com/v1
kind: Ingress
metadata:
  name: custom-ingress
  namespace: default
status:
  loadBalancer:
    ingress:
      - ip: 203.0.113.19
`},
		},
		// Gateway v1 status.addresses leases IPAddress and empty-type entries while ignoring Hostname, blank values, and nil bodies.
		{
			desc:          "gateway.networking.k8s.io/v1 IPAddress and empty-type status addresses",
			inputResource: gatewayV1Resource,
			manifests: []string{
				"",
				`apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: my-gateway
  namespace: app-ns
status:
  addresses:
    - type: IPAddress
      value: " 203.0.113.20 "
    - value: 198.51.100.20
    - type: Hostname
      value: gateway.example.com
    - type: IPAddress
      value: ""
    - type: IPAddress
      value: "   "
`,
			},
			wantLeasedIPs: []string{"203.0.113.20", "198.51.100.20"},
		},
		// Gateway v1beta1 status.addresses is also accepted because GKE Gateway controller writes status updates via v1beta1.
		{
			desc:          "gateway.networking.k8s.io/v1beta1 status address",
			inputResource: gatewayV1Beta1Resource,
			manifests: []string{`apiVersion: gateway.networking.k8s.io/v1beta1
kind: Gateway
metadata:
  name: my-gateway-beta
  namespace: app-ns
status:
  addresses:
    - type: IPAddress
      value: 203.0.113.21
`},
			wantLeasedIPs: []string{"203.0.113.21"},
		},
		// Non-gateway.networking.k8s.io resource with kind gateway is ignored and records no VIP leases.
		{
			desc: "unsupported gateway APIVersion is ignored",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "custom.example.com/v1",
				Kind:       "gateway",
				Namespace:  "app-ns",
				Name:       "custom-gateway",
			},
			manifests: []string{`apiVersion: custom.example.com/v1
kind: Gateway
metadata:
  name: custom-gateway
  namespace: app-ns
status:
  addresses:
    - type: IPAddress
      value: 203.0.113.29
`},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			logs := make([]*k8saudit.ResourceManifestLog, 0, len(tc.manifests))
			for _, rawYAML := range tc.manifests {
				var bodyReader *structured.NodeReader
				if rawYAML != "" {
					yamlNode, err := structured.FromYAML(rawYAML)
					if err != nil {
						t.Fatalf("structured.FromYAML() failed: %v", err)
					}
					bodyReader = structured.NewNodeReader(yamlNode)
				}
				logs = append(logs, &k8saudit.ResourceManifestLog{
					Log:                testlog.NewMockLog(testTime),
					ResourceBodyReader: bodyReader,
				})
			}
			input := k8saudit.ResourceManifestLogGroupMap{
				"resource": {Resource: tc.inputResource, Logs: logs},
			}

			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, ipLeaseHistoryDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), input),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(
				tc.wantLeasedIPs,
				got.GetAllIdentifiers(),
				cmpopts.SortSlices(func(a, b string) bool { return a < b }),
				cmpopts.EquateEmpty(),
			); diff != "" {
				t.Errorf("GetAllIdentifiers() diff (-want +got):\n%s", diff)
			}
			for _, ip := range tc.wantLeasedIPs {
				lease, err := got.GetResourceLeaseHolderAt(ip, testTime)
				if err != nil {
					t.Fatalf("GetResourceLeaseHolderAt(%q) unexpected error: %v", ip, err)
				}
				if diff := cmp.Diff(tc.inputResource, lease.Holder); diff != "" {
					t.Errorf("GetResourceLeaseHolderAt(%q) holder diff (-want +got):\n%s", ip, diff)
				}
			}
		})
	}
}
