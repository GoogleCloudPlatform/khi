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
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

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

type ipLeaseDiscoveryTestCase struct {
	desc             string
	inputResource    *k8saudit.ResourceIdentity
	inputManifest    string
	extraManifests   []string
	nilBodyReader    bool
	wantLeasedIPs    []string
	wantNotLeasedIPs []string
}

func assertIPLeaseDiscoveryCase(t *testing.T, testTime time.Time, tc ipLeaseDiscoveryTestCase) {
	t.Helper()
	var logs []*k8saudit.ResourceManifestLog
	for _, rawYAML := range tc.extraManifests {
		yamlNode, err := structured.FromYAML(rawYAML)
		if err != nil {
			t.Fatalf("structured.FromYAML() failed: %v", err)
		}
		logs = append(logs, &k8saudit.ResourceManifestLog{
			Log:                testlog.NewMockLog(testTime),
			ResourceBodyReader: structured.NewNodeReader(yamlNode),
		})
	}
	var bodyReader *structured.NodeReader
	if !tc.nilBodyReader {
		yamlNode, err := structured.FromYAML(tc.inputManifest)
		if err != nil {
			t.Fatalf("structured.FromYAML() failed: %v", err)
		}
		bodyReader = structured.NewNodeReader(yamlNode)
	}
	logs = append(logs, &k8saudit.ResourceManifestLog{
		Log:                testlog.NewMockLog(testTime),
		ResourceBodyReader: bodyReader,
	})

	input := k8saudit.ResourceManifestLogGroupMap{
		"resource": {
			Resource: tc.inputResource,
			Logs:     logs,
		},
	}

	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	got, _, err := inspectiontest.Run(t, ctx, ipLeaseHistoryDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
		tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), input),
	)
	if err != nil {
		t.Fatalf("inspectiontest.Run() failed: %v", err)
	}

	gotIDs := got.GetAllIdentifiers()
	slices.Sort(gotIDs)
	wantIDs := slices.Clone(tc.wantLeasedIPs)
	slices.Sort(wantIDs)
	if len(wantIDs) == 0 && len(gotIDs) == 0 {
		wantIDs = nil
		gotIDs = nil
	}
	if diff := cmp.Diff(wantIDs, gotIDs); diff != "" {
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
	for _, ip := range tc.wantNotLeasedIPs {
		if lease, err := got.GetResourceLeaseHolderAt(ip, testTime); err == nil {
			t.Errorf("GetResourceLeaseHolderAt(%q) = %+v, want error (not leased)", ip, lease)
		}
	}
}

func TestIPLeaseHistoryDiscoveryTask_Node(t *testing.T) {
	testTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	nodeResource := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "node",
		Name:       "test-node-1",
	}

	testCases := []ipLeaseDiscoveryTestCase{
		// Single IPv4 InternalIP on a core/v1 Node records a lease for that IP.
		{
			desc:          "single IPv4 InternalIP node manifest",
			inputResource: nodeResource,
			inputManifest: `apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: InternalIP
      address: 10.0.0.1
`,
			wantLeasedIPs: []string{"10.0.0.1"},
		},
		// Dual-stack IPv4 and IPv6 InternalIP entries on a Node record leases for both addresses.
		{
			desc:          "dual-stack IPv4 and IPv6 InternalIP node manifest",
			inputResource: nodeResource,
			inputManifest: `apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: InternalIP
      address: 10.0.0.1
    - type: InternalIP
      address: fd00::1
`,
			wantLeasedIPs: []string{"10.0.0.1", "fd00::1"},
		},
		// Hostname, ExternalIP, and empty InternalIP entries are ignored while valid InternalIP is leased.
		{
			desc:          "ignores Hostname, ExternalIP, and empty InternalIP entries",
			inputResource: nodeResource,
			inputManifest: `apiVersion: v1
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
			wantLeasedIPs:    []string{"10.10.0.5"},
			wantNotLeasedIPs: []string{"test-node-1", "203.0.113.10", ""},
		},
		// Node manifest without status.addresses completes without error and records no leases.
		{
			desc:          "missing status.addresses",
			inputResource: nodeResource,
			inputManifest: `apiVersion: v1
kind: Node
metadata:
  name: test-node-1
status: {}
`,
			wantNotLeasedIPs: []string{"10.0.0.1"},
		},
		// Node manifest log with a nil ResourceBodyReader is skipped gracefully without error.
		{
			desc:             "nil ResourceBodyReader",
			inputResource:    nodeResource,
			nilBodyReader:    true,
			wantNotLeasedIPs: []string{"10.0.0.1"},
		},
		// Non-core/v1 resource with kind node is ignored and records no leases.
		{
			desc: "non-core/v1 node resource is ignored",
			inputResource: &k8saudit.ResourceIdentity{
				APIVersion: "custom.example.com/v1",
				Kind:       "node",
				Name:       "test-node-1",
			},
			inputManifest: `apiVersion: custom.example.com/v1
kind: Node
metadata:
  name: test-node-1
status:
  addresses:
    - type: InternalIP
      address: 10.0.0.99
`,
			wantNotLeasedIPs: []string{"10.0.0.99"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			assertIPLeaseDiscoveryCase(t, testTime, tc)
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
	gatewayResource := &k8saudit.ResourceIdentity{
		APIVersion: "gateway.networking.k8s.io/v1",
		Kind:       "gateway",
		Namespace:  "app-ns",
		Name:       "my-gateway",
	}

	testCases := []ipLeaseDiscoveryTestCase{
		// Core v1 Service skips an earlier manifest without loadBalancer status and leases non-empty trimmed IPs while ignoring blank or hostname-only entries.
		{
			desc:          "core/v1 service loadBalancer ingress IPs",
			inputResource: serviceResource,
			extraManifests: []string{`apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
status: {}
`},
			inputManifest: `apiVersion: v1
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
			wantLeasedIPs:    []string{"198.51.100.1", "203.0.113.5"},
			wantNotLeasedIPs: []string{"", "   ", "lb.example.com"},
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
			inputManifest: `apiVersion: custom.example.com/v1
kind: Service
metadata:
  name: custom-service
  namespace: default
status:
  loadBalancer:
    ingress:
      - ip: 198.51.100.9
`,
			wantNotLeasedIPs: []string{"198.51.100.9"},
		},
		// Service manifest with nil ResourceBodyReader is skipped gracefully without error.
		{
			desc:             "service with nil ResourceBodyReader",
			inputResource:    serviceResource,
			nilBodyReader:    true,
			wantNotLeasedIPs: []string{"198.51.100.1"},
		},
		// Ingress status.loadBalancer.ingress entries lease valid IPs and ignore empty or whitespace-only values.
		{
			desc:          "ingress loadBalancer ingress IPs",
			inputResource: ingressResource,
			inputManifest: `apiVersion: networking.k8s.io/v1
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
`,
			wantLeasedIPs:    []string{"203.0.113.10"},
			wantNotLeasedIPs: []string{"", "  "},
		},
		// Gateway status.addresses leases IPAddress and empty-type entries while ignoring Hostname and blank values.
		{
			desc:          "gateway IPAddress and empty-type status addresses",
			inputResource: gatewayResource,
			inputManifest: `apiVersion: gateway.networking.k8s.io/v1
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
			wantLeasedIPs:    []string{"203.0.113.20", "198.51.100.20"},
			wantNotLeasedIPs: []string{"gateway.example.com", "", "   "},
		},
		// Gateway manifest with nil ResourceBodyReader is skipped gracefully without error.
		{
			desc:             "gateway with nil ResourceBodyReader",
			inputResource:    gatewayResource,
			nilBodyReader:    true,
			wantNotLeasedIPs: []string{"203.0.113.20"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			assertIPLeaseDiscoveryCase(t, testTime, tc)
		})
	}
}
