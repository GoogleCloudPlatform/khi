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
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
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

func TestK8sAuditDiscoveryTasks_DryRun(t *testing.T) {
	testCases := []struct {
		desc string
		task coretask.Task[cloudlb.ResourceIdentityMap]
	}{
		// ForwardingRule discovery task returns nil in DryRun mode.
		{desc: "forwarding rule", task: k8sAuditForwardingRuleDiscoveryTask},
		// URLMap discovery task returns nil in DryRun mode.
		{desc: "url map", task: k8sAuditURLMapDiscoveryTask},
		// TargetProxy discovery task returns nil in DryRun mode.
		{desc: "target proxy", task: k8sAuditTargetProxyDiscoveryTask},
		// NEGToService discovery task returns nil in DryRun mode.
		{desc: "neg to service", task: k8sAuditNEGToServiceDiscoveryTask},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, tc.task, inspectioncore.TaskModeDryRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), k8saudit.ResourceManifestLogGroupMap{}),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if got != nil {
				t.Errorf("DryRun got %v, want nil", got)
			}
		})
	}

	// NEGToBackendService discovery task returns nil in DryRun mode.
	t.Run("neg to backend service", func(t *testing.T) {
		ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
		got, _, err := inspectiontest.Run(t, ctx, k8sAuditNEGToBackendServiceDiscoveryTask, inspectioncore.TaskModeDryRun, map[string]any{},
			tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), k8saudit.ResourceManifestLogGroupMap{}),
		)
		if err != nil {
			t.Fatalf("inspectiontest.Run() failed: %v", err)
		}
		if got != nil {
			t.Errorf("DryRun got %v, want nil", got)
		}
	})
}

func TestK8sAuditEntryDiscoveryTasks(t *testing.T) {
	ingressID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "my-ingress"}
	gatewayID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "app-ns", Name: "my-gateway"}
	gatewayBetaID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1beta1", Kind: "gateway", Namespace: "app-ns", Name: "my-gateway-beta"}
	l4ServiceID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "my-l4-service"}

	manifests := k8saudit.ResourceManifestLogGroupMap{
		"namespace-scope": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
			APIVersion: "networking.k8s.io/v1",
			Kind:       "ingress",
			Namespace:  "default",
		}, `apiVersion: networking.k8s.io/v1
kind: Ingress
`),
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
`),
		"gateway": buildManifestLogGroup(t, gatewayID, "", `apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: my-gateway
  namespace: app-ns
  annotations:
    networking.gke.io/forwarding-rules: "/projects/123456/global/forwardingRules/gkegw1-xxxx-app-ns-my-gateway-http, /projects/123456/regions/us-central1/forwardingRules/gkegw1-xxxx-app-ns-my-gateway-https, , /"
    networking.gke.io/url-maps: "/projects/123456/global/urlMaps/gkegw1-xxxx-app-ns-my-gateway-abcd1234"
    networking.gke.io/target-http-proxies: "/projects/123456/global/targetHttpProxies/gkegw1-tp-http"
    networking.gke.io/target-https-proxies: "gkegw1-tp-https"
    networking.gke.io/target-tcp-proxies: "/projects/123456/global/targetTcpProxies/gkegw1-tp-tcp"
`),
		"gateway-beta": buildManifestLogGroup(t, gatewayBetaID, `apiVersion: gateway.networking.k8s.io/v1beta1
kind: Gateway
metadata:
  name: my-gateway-beta
  namespace: app-ns
  annotations:
    networking.gke.io/forwarding-rules: "/projects/123456/regions/us-central1/forwardingRules/gkegw1-beta-fr"
`),
		"custom-ingress": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
			APIVersion: "custom.example.com/v1",
			Kind:       "ingress",
			Namespace:  "default",
			Name:       "custom-ingress",
		}, `apiVersion: custom.example.com/v1
kind: Ingress
metadata:
  annotations:
    ingress.kubernetes.io/forwarding-rule: should-ignore-ingress
`),
		"custom-gateway": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
			APIVersion: "custom.example.com/v1",
			Kind:       "gateway",
			Namespace:  "app-ns",
			Name:       "custom-gateway",
		}, `apiVersion: custom.example.com/v1
kind: Gateway
metadata:
  annotations:
    networking.gke.io/forwarding-rules: "/projects/123456/global/forwardingRules/should-ignore-gateway"
`),
		"l4-service": buildManifestLogGroup(t, l4ServiceID, `apiVersion: v1
kind: Service
metadata:
  name: my-l4-service
  namespace: app-ns
  annotations:
    service.kubernetes.io/tcp-forwarding-rule: k8s2-tcp-xxxx-app-ns-my-l4-service
`),
		"custom-service": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
			APIVersion: "custom.example.com/v1",
			Kind:       "service",
			Namespace:  "app-ns",
			Name:       "custom-l4-service",
		}, `apiVersion: custom.example.com/v1
kind: Service
metadata:
  annotations:
    service.kubernetes.io/tcp-forwarding-rule: should-ignore
`),
		"blank-gateway": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
			APIVersion: "gateway.networking.k8s.io/v1",
			Kind:       "gateway",
			Namespace:  "app-ns",
			Name:       "blank-gateway",
		}, `apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: blank-gateway
  namespace: app-ns
  annotations:
    networking.gke.io/forwarding-rules: "  "
    networking.gke.io/url-maps: "   "
`),
	}

	testCases := []struct {
		desc string
		task coretask.Task[cloudlb.ResourceIdentityMap]
		want cloudlb.ResourceIdentityMap
	}{
		// ForwardingRule discovery extracts Ingress HTTP/HTTPS annotations, normalized Gateway paths, and core/v1 Service TCP forwarding rules.
		{
			desc: "forwarding rule discovery",
			task: k8sAuditForwardingRuleDiscoveryTask,
			want: cloudlb.ResourceIdentityMap{
				"k8s-fw-default-my-ingress":           ingressID,
				"k8s-fws-default-my-ingress":          ingressID,
				"gkegw1-xxxx-app-ns-my-gateway-http":  gatewayID,
				"gkegw1-xxxx-app-ns-my-gateway-https": gatewayID,
				"gkegw1-beta-fr":                      gatewayBetaID,
				"k8s2-tcp-xxxx-app-ns-my-l4-service":  l4ServiceID,
			},
		},
		// URLMap discovery extracts Ingress annotations and normalized Gateway url-maps paths while ignoring blank annotations.
		{
			desc: "url map discovery",
			task: k8sAuditURLMapDiscoveryTask,
			want: cloudlb.ResourceIdentityMap{
				"k8s-um-default-my-ingress":              ingressID,
				"gkegw1-xxxx-app-ns-my-gateway-abcd1234": gatewayID,
			},
		},
		// TargetProxy discovery extracts HTTP/HTTPS Ingress annotations and protocol-specific Gateway target proxy annotations.
		{
			desc: "target proxy discovery",
			task: k8sAuditTargetProxyDiscoveryTask,
			want: cloudlb.ResourceIdentityMap{
				"k8s-tp-default-my-ingress":  ingressID,
				"k8s-tps-default-my-ingress": ingressID,
				"gkegw1-tp-http":             gatewayID,
				"gkegw1-tp-https":            gatewayID,
				"gkegw1-tp-tcp":              gatewayID,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, tc.task, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), manifests),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s diff (-want +got):\n%s", tc.desc, diff)
			}
		})
	}
}

func TestK8sAuditNEGToServiceDiscoveryTask(t *testing.T) {
	serviceID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	snegOwnerSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "owner-svc"}
	snegLabelSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "label-svc"}
	snegOwnerID := &k8saudit.ResourceIdentity{APIVersion: "networking.gke.io/v1beta1", Kind: "servicenetworkendpointgroup", Namespace: "app-ns", Name: "neg-from-owner"}
	snegLabelID := &k8saudit.ResourceIdentity{APIVersion: "networking.gke.io/v1beta1", Kind: "servicenetworkendpointgroup", Namespace: "app-ns", Name: "neg-from-label"}

	testCases := []struct {
		desc      string
		manifests func(t *testing.T) k8saudit.ResourceManifestLogGroupMap
		want      cloudlb.ResourceIdentityMap
	}{
		// Service neg-status annotations and SNEG ownerReferences/service-name labels resolve strictly to core/v1 Service identities.
		{
			desc: "service neg-status and SNEG ownerRefs/labels map strictly to core/v1 Service",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"service": buildManifestLogGroup(t, serviceID, "", `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"k8s1-abcd1234-default-my-service-80-12345678","443":""},"zones":["us-central1-a"]}'
`),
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
					"sneg-no-service": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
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
			want: cloudlb.ResourceIdentityMap{
				"k8s1-abcd1234-default-my-service-80-12345678": serviceID,
				"neg-from-owner": snegOwnerSvcID,
				"neg-from-label": snegLabelSvcID,
			},
		},
		// Non-resource groups, non-core/v1 services, and malformed neg-status annotations are ignored cleanly.
		{
			desc: "ignores non-resource, non-core/v1 service, and malformed neg-status",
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
					"custom-sneg": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "custom.example.com/v1beta1",
						Kind:       "servicenetworkendpointgroup",
						Namespace:  "default",
						Name:       "custom-sneg",
					}, `apiVersion: custom.example.com/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  labels:
    networking.gke.io/service-name: should-ignore
`),
					"malformed-service": buildManifestLogGroup(t, serviceID, `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
  annotations:
    cloud.google.com/neg-status: "{invalid-json"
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
			want: cloudlb.ResourceIdentityMap{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, k8sAuditNEGToServiceDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), tc.manifests(t)),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("k8sAuditNEGToServiceDiscoveryTask diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestK8sAuditNEGToBackendServiceDiscoveryTask(t *testing.T) {
	ingressID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "my-ingress"}
	serviceID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	snegID := &k8saudit.ResourceIdentity{APIVersion: "networking.gke.io/v1beta1", Kind: "servicenetworkendpointgroup", Namespace: "default", Name: "k8s1-sneg-backend"}

	testCases := []struct {
		desc      string
		manifests func(t *testing.T) k8saudit.ResourceManifestLogGroupMap
		want      k8scommon.NEGToBackendServiceMap
	}{
		// Ingress backends matching Service neg-status NEGs or SNEG names emit identity NEG->BackendService edges while unmatched or blank backends are skipped.
		{
			desc: "matches Ingress backends against Service neg-status and SNEG names",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"ingress": buildManifestLogGroup(t, ingressID, "", `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
  annotations:
    ingress.kubernetes.io/backends: '{"k8s1-svc-neg":"HEALTHY","k8s1-sneg-backend":"HEALTHY","bs-unmatched":"HEALTHY","":"IGNORED"}'
`),
					"service": buildManifestLogGroup(t, serviceID, "", `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: default
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"k8s1-svc-neg"}}'
`),
					"sneg": buildManifestLogGroup(t, snegID, `apiVersion: networking.gke.io/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  name: k8s1-sneg-backend
  namespace: default
`),
				}
			},
			want: k8scommon.NEGToBackendServiceMap{
				"k8s1-svc-neg":      {"k8s1-svc-neg"},
				"k8s1-sneg-backend": {"k8s1-sneg-backend"},
			},
		},
		// Non-resource groups, malformed Ingress backends JSON, and missing annotations produce an empty map without error.
		{
			desc: "ignores non-resource groups and malformed or missing backends annotations",
			manifests: func(t *testing.T) k8saudit.ResourceManifestLogGroupMap {
				return k8saudit.ResourceManifestLogGroupMap{
					"namespace-scope": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "networking.k8s.io/v1",
						Kind:       "ingress",
						Namespace:  "default",
					}, `apiVersion: networking.k8s.io/v1
kind: Ingress
`),
					"custom-ingress": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "custom.example.com/v1",
						Kind:       "ingress",
						Namespace:  "default",
						Name:       "custom-ingress",
					}, `apiVersion: custom.example.com/v1
kind: Ingress
metadata:
  annotations:
    ingress.kubernetes.io/backends: '{"k8s1-custom-only":"HEALTHY"}'
`),
					"custom-sneg": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "custom.example.com/v1beta1",
						Kind:       "servicenetworkendpointgroup",
						Namespace:  "default",
						Name:       "k8s1-custom-only",
					}, `apiVersion: custom.example.com/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  name: k8s1-custom-only
`),
					"service-for-custom-ingress": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "core/v1",
						Kind:       "service",
						Namespace:  "default",
						Name:       "svc-custom-ingress",
					}, `apiVersion: v1
kind: Service
metadata:
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"k8s1-custom-only"}}'
`),
					"ingress-for-custom-sneg": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "networking.k8s.io/v1",
						Kind:       "ingress",
						Namespace:  "default",
						Name:       "ing-custom-sneg",
					}, `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  annotations:
    ingress.kubernetes.io/backends: '{"k8s1-sneg-wrong-ver":"HEALTHY"}'
`),
					"wrong-ver-sneg": buildManifestLogGroup(t, &k8saudit.ResourceIdentity{
						APIVersion: "custom.example.com/v1beta1",
						Kind:       "servicenetworkendpointgroup",
						Namespace:  "default",
						Name:       "k8s1-sneg-wrong-ver",
					}, `apiVersion: custom.example.com/v1beta1
kind: ServiceNetworkEndpointGroup
metadata:
  name: k8s1-sneg-wrong-ver
`),
					"malformed-ingress": buildManifestLogGroup(t, ingressID, `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
  annotations:
    ingress.kubernetes.io/backends: "{not-json"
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
				}
			},
			want: k8scommon.NEGToBackendServiceMap{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, k8sAuditNEGToBackendServiceDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8saudit.ManifestGeneratorTaskID.Ref(), tc.manifests(t)),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("k8sAuditNEGToBackendServiceDiscoveryTask diff (-want +got):\n%s", diff)
			}
		})
	}
}
