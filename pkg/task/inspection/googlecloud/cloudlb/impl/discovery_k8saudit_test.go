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

package cloudlb_impl

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func buildManifestLogGroup(t *testing.T, id *k8saudit.ResourceIdentity, yamlManifests ...string) *k8saudit.ResourceManifestLogGroup {
	t.Helper()
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	logs := make([]*k8saudit.ResourceManifestLog, 0, len(yamlManifests))
	for _, y := range yamlManifests {
		if y == "" {
			logs = append(logs, &k8saudit.ResourceManifestLog{
				Log:                testlog.NewMockLog(ts),
				ResourceBodyReader: nil,
			})
			continue
		}
		node, err := structured.FromYAML(y)
		if err != nil {
			t.Fatalf("structured.FromYAML() failed: %v", err)
		}
		logs = append(logs, &k8saudit.ResourceManifestLog{
			Log:                testlog.NewMockLog(ts),
			ResourceBodyReader: structured.NewNodeReader(node),
		})
	}
	return &k8saudit.ResourceManifestLogGroup{
		Resource: id,
		Logs:     logs,
	}
}

func TestK8sAuditLBTopologyDiscoveryTask_DryRun(t *testing.T) {
	// DryRun mode returns an empty initialized LBTopology without inspecting manifests.
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	got, _, err := inspectiontest.Run(t, ctx, k8sAuditLBTopologyDiscoveryTask, inspectioncore.TaskModeDryRun, map[string]any{},
		tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), k8saudit.ResourceManifestLogGroupMap{}),
		tasktest.Given(k8scommon.NEGNamesInventoryTaskID.Ref(), k8scommon.NEGNameToResourceIdentityMap{}),
		tasktest.Given(k8scommon.NEGToBackendServiceInventoryTaskID.Ref(), k8scommon.NEGToBackendServiceMap{}),
	)
	if err != nil {
		t.Fatalf("inspectiontest.Run() failed: %v", err)
	}
	if diff := cmp.Diff(cloudlb.NewLBTopology(), got); diff != "" {
		t.Errorf("DryRun topology diff (-want +got):\n%s", diff)
	}
}

func TestK8sAuditLBTopologyDiscoveryTask_Run(t *testing.T) {
	ingressID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "my-ingress"}
	gatewayID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "app-ns", Name: "my-gateway"}
	serviceID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	snegOwnerSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "owner-svc"}
	snegLabelSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "label-svc"}
	snegOwnerID := &k8saudit.ResourceIdentity{APIVersion: "networking.gke.io/v1beta1", Kind: "servicenetworkendpointgroup", Namespace: "app-ns", Name: "neg-from-owner"}
	snegLabelID := &k8saudit.ResourceIdentity{APIVersion: "networking.gke.io/v1beta1", Kind: "servicenetworkendpointgroup", Namespace: "app-ns", Name: "neg-from-label"}
	fallbackSNEGID := k8saudit.ResourceIdentity{APIVersion: "networking.gke.io/v1beta1", Kind: "servicenetworkendpointgroup", Namespace: "default", Name: "neg-fallback"}

	testCases := []struct {
		desc                string
		manifests           func(t *testing.T) k8saudit.ResourceManifestLogGroupMap
		negNames            k8scommon.NEGNameToResourceIdentityMap
		negToBackendService k8scommon.NEGToBackendServiceMap
		want                *cloudlb.LBTopology
	}{
		// Ingress annotations, backends cross-match, and status VIP populate ForwardingRule, URLMap, TargetProxy, BackendService, and VIP maps.
		{
			desc: "ingress annotations, backends, and VIP",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"ingress": buildManifestLogGroup(t, ingressID, "", `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
  annotations:
    ingress.kubernetes.io/forwarding-rule: k8s-fw-default-my-ingress
    ingress.kubernetes.io/https-forwarding-rule: k8s-fws-default-my-ingress
    ingress.kubernetes.io/url-map: k8s-um-default-my-ingress
    ingress.kubernetes.io/target-proxy: k8s-tp-default-my-ingress
    ingress.kubernetes.io/https-target-proxy: k8s-tps-default-my-ingress
    ingress.kubernetes.io/backends: '{"k8s1-abcd1234-default-my-service-80-12345678":"HEALTHY","bs-unmatched":"HEALTHY","":"IGNORED"}'
status:
  loadBalancer:
    ingress:
      - ip: 203.0.113.10
      - ip: ""
`),
					"service": buildManifestLogGroup(t, serviceID, "", `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"k8s1-abcd1234-default-my-service-80-12345678","443":""},"zones":["us-central1-a"]}'
status:
  loadBalancer:
    ingress:
      - ip: 198.51.100.1
`),
				}
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{
					"k8s-fw-default-my-ingress":  ingressID,
					"k8s-fws-default-my-ingress": ingressID,
				},
				URLMapToEntry: map[string]*k8saudit.ResourceIdentity{
					"k8s-um-default-my-ingress": ingressID,
				},
				TargetProxyToEntry: map[string]*k8saudit.ResourceIdentity{
					"k8s-tp-default-my-ingress":  ingressID,
					"k8s-tps-default-my-ingress": ingressID,
				},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{
					"k8s1-abcd1234-default-my-service-80-12345678": serviceID,
				},
				NEGToService: map[string]*k8saudit.ResourceIdentity{
					"k8s1-abcd1234-default-my-service-80-12345678": serviceID,
				},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{
					"203.0.113.10": ingressID,
					"198.51.100.1": serviceID,
				},
			},
		},
		// Gateway JSON-array, comma-separated, and single-value annotations plus IPAddress status addresses populate maps cleanly.
		{
			desc: "gateway annotations and status addresses",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"gateway": buildManifestLogGroup(t, gatewayID, "", `apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: my-gateway
  namespace: app-ns
  annotations:
    networking.gke.io/forwarding-rules: '["gkegw1-xxxx-app-ns-my-gateway-http","gkegw1-xxxx-app-ns-my-gateway-https",""]'
    networking.gke.io/url-map: gkegw1-xxxx-app-ns-my-gateway-abcd1234
    networking.gke.io/target-proxies: "gkegw1-tp-http, gkegw1-tp-https"
status:
  addresses:
    - type: IPAddress
      value: 203.0.113.20
    - value: 198.51.100.20
    - type: Hostname
      value: gateway.example.com
    - type: IPAddress
      value: ""
`),
				}
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{
					"gkegw1-xxxx-app-ns-my-gateway-http":  gatewayID,
					"gkegw1-xxxx-app-ns-my-gateway-https": gatewayID,
				},
				URLMapToEntry: map[string]*k8saudit.ResourceIdentity{
					"gkegw1-xxxx-app-ns-my-gateway-abcd1234": gatewayID,
				},
				TargetProxyToEntry: map[string]*k8saudit.ResourceIdentity{
					"gkegw1-tp-http":  gatewayID,
					"gkegw1-tp-https": gatewayID,
				},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{},
				NEGToService:            map[string]*k8saudit.ResourceIdentity{},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{
					"203.0.113.20":  gatewayID,
					"198.51.100.20": gatewayID,
				},
			},
		},
		// SNEG ownerReferences, service-name labels, fallback NEGNames inventory, and NEGToBackendService cross-join populate NEGToService and BackendServiceToService.
		{
			desc: "SNEG ownerRefs, labels, fallback NEG inventory, and NEG-to-BackendService cross-join",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"sneg-owner": buildManifestLogGroup(t, snegOwnerID, "", `apiVersion: networking.gke.io/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  name: neg-from-owner
  namespace: app-ns
  ownerReferences:
    - kind: Deployment
      name: ignored-deploy
    - kind: Service
      name: owner-svc
`),
					"sneg-label": buildManifestLogGroup(t, snegLabelID, `apiVersion: networking.gke.io/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  name: neg-from-label
  namespace: app-ns
  labels:
    networking.gke.io/service-name: label-svc
`),
					"sneg-empty": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "networking.gke.io/v1beta1",
						Kind:       "servicenetworkendpointgroup",
						Namespace:  "app-ns",
						Name:       "neg-no-service",
					}, `apiVersion: networking.gke.io/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  name: neg-no-service
  namespace: app-ns
`),
				}
			},
			negNames: k8scommon.NEGNameToResourceIdentityMap{
				"neg-from-owner": *snegOwnerID,
				"neg-fallback":   fallbackSNEGID,
			},
			negToBackendService: k8scommon.NEGToBackendServiceMap{
				"neg-from-owner": "bs-owner",
				"neg-from-label": "bs-label",
				"neg-fallback":   "bs-fallback",
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{},
				URLMapToEntry:         map[string]*k8saudit.ResourceIdentity{},
				TargetProxyToEntry:    map[string]*k8saudit.ResourceIdentity{},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{
					"bs-owner":    snegOwnerSvcID,
					"bs-label":    snegLabelSvcID,
					"bs-fallback": &fallbackSNEGID,
				},
				NEGToService: map[string]*k8saudit.ResourceIdentity{
					"neg-from-owner": snegOwnerSvcID,
					"neg-from-label": snegLabelSvcID,
					"neg-fallback":   &fallbackSNEGID,
				},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{},
			},
		},
		// Malformed JSON annotations, non-resource groups, and non-core/v1 service resources are ignored without error.
		{
			desc: "malformed JSON annotations and ignored resource types do not crash",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"namespace-scope": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "service",
						Namespace:  "default",
					}, `apiVersion: v1
kind: Service
`),
					"custom-service": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "custom.example.com/v1",
						Kind:       "service",
						Namespace:  "default",
						Name:       "custom-svc",
					}, `apiVersion: custom.example.com/v1
kind: Service
metadata:
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"should-ignore"}}'
`),
					"malformed-ingress": buildManifestLogGroup(t, ingressID, `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
  annotations:
    ingress.kubernetes.io/backends: "{not-json"
`),
					"malformed-gateway": buildManifestLogGroup(t, gatewayID, `apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: my-gateway
  namespace: app-ns
  annotations:
    networking.gke.io/forwarding-rules: '["unterminated'
`),
					"malformed-service": buildManifestLogGroup(t, serviceID, `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
  annotations:
    cloud.google.com/neg-status: "{invalid-json"
`),
					"plain-ingress": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "networking.k8s.io/v1",
						Kind:       "ingress",
						Namespace:  "default",
						Name:       "plain-ingress",
					}, `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: plain-ingress
  namespace: default
`),
					"plain-service": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "service",
						Namespace:  "default",
						Name:       "plain-service",
					}, `apiVersion: v1
kind: Service
metadata:
  name: plain-service
  namespace: default
`),
				}
			},
			want: cloudlb.NewLBTopology(),
		},
		// Existing NEG-to-BackendService mapping takes precedence over an identically named Ingress backend fallback.
		{
			desc: "NEG-to-BackendService mapping is not overwritten by Ingress backend fallback",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"ingress": buildManifestLogGroup(t, ingressID, `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
  annotations:
    ingress.kubernetes.io/backends: '{"neg-fallback":"HEALTHY"}'
`),
					"service": buildManifestLogGroup(t, serviceID, `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"neg-primary"}}'
`),
				}
			},
			negNames: k8scommon.NEGNameToResourceIdentityMap{
				"neg-fallback": fallbackSNEGID,
			},
			negToBackendService: k8scommon.NEGToBackendServiceMap{
				"neg-primary": "neg-fallback",
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{},
				URLMapToEntry:         map[string]*k8saudit.ResourceIdentity{},
				TargetProxyToEntry:    map[string]*k8saudit.ResourceIdentity{},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{
					"neg-fallback": serviceID,
				},
				NEGToService: map[string]*k8saudit.ResourceIdentity{
					"neg-primary":  serviceID,
					"neg-fallback": &fallbackSNEGID,
				},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, k8sAuditLBTopologyDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), tc.manifests(t)),
				tasktest.Given(k8scommon.NEGNamesInventoryTaskID.Ref(), tc.negNames),
				tasktest.Given(k8scommon.NEGToBackendServiceInventoryTaskID.Ref(), tc.negToBackendService),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("k8sAuditLBTopologyDiscoveryTask diff (-want +got):\n%s", diff)
			}
		})
	}
}
