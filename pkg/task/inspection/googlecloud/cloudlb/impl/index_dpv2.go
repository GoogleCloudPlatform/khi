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
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/dpv2policy"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// dpv2MatchWindow bounds the timestamp skew between an L4 Passthrough flow log interval and a matching Dataplane V2 policy-action log.
	dpv2MatchWindow = 2 * time.Second
	dpv2DirIngress  = "ingress"
)

var (
	dpv2IngressPodIndexTaskID = taskid.NewDefaultImplementationID[*dpv2IngressPodIndex](cloudlb.TaskIDPrefix + "l4/dpv2-ingress-pod-index")

	// dpv2IngressPodIndexTask optionally indexes Dataplane V2 ingress policy-action logs by (srcIP, srcPort, protocol) when that feature is active.
	dpv2IngressPodIndexTask = inspectiontaskbase.DefineInspectionTask(
		dpv2IngressPodIndexTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*dpv2IngressPodIndex] {
			dpv2Logs := coretask.UseOptional(b, dpv2policy.ListLogEntriesTaskID.Ref(coretask.FromActiveGraph))
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*dpv2IngressPodIndex, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return buildDPv2IngressPodIndex(nil), nil
				}
				rawLogs, ok := dpv2Logs.Get(ctx)
				if !ok {
					return buildDPv2IngressPodIndex(nil), nil
				}
				return buildDPv2IngressPodIndex(rawLogs), nil
			}
		},
	)
)

type dpv2IngressKey struct {
	srcIP    string
	srcPort  int
	protocol string
}

type dpv2IngressObservation struct {
	timestamp time.Time
	pod       *k8saudit.ResourceIdentity
}

type dpv2IngressPodIndex struct {
	entries map[dpv2IngressKey][]dpv2IngressObservation
}

type dpv2PodLookupQuery struct {
	clientIP         string
	serverVMIP       string
	clientPort       int
	protocol         string
	windowStart      time.Time
	windowEnd        time.Time
	serviceNamespace string
}

func buildDPv2IngressPodIndex(logs []*log.Log) *dpv2IngressPodIndex {
	entries := make(map[dpv2IngressKey][]dpv2IngressObservation)
	for _, l := range logs {
		action := dpv2policy.ExtractPolicyAction(l.NodeReader)
		proto := strings.ToLower(strings.TrimSpace(action.Protocol))
		if action.Direction != dpv2DirIngress || !action.Destination.IsPod() || action.Source.IP == "" || action.Source.Port <= 0 || proto == "" {
			continue
		}
		key := dpv2IngressKey{
			srcIP:    action.Source.IP,
			srcPort:  action.Source.Port,
			protocol: proto,
		}
		entries[key] = append(entries[key], dpv2IngressObservation{
			timestamp: l.Timestamp,
			pod:       newPodIdentity(action.Destination.PodNamespace, action.Destination.PodName),
		})
	}
	for _, bucket := range entries {
		slices.SortFunc(bucket, func(a, b dpv2IngressObservation) int {
			return a.timestamp.Compare(b.timestamp)
		})
	}
	return &dpv2IngressPodIndex{entries: entries}
}

// lookupPod resolves the backend Pod for an L4 flow, trying direct (clientIP, clientPort) first for Local/same-node flows
// and falling back to 2-hop SNAT (serverVMIP, clientPort) for Cluster cross-node forwarding.
func (idx *dpv2IngressPodIndex) lookupPod(q dpv2PodLookupQuery) *k8saudit.ResourceIdentity {
	if q.clientPort <= 0 || q.protocol == "" {
		return nil
	}
	if q.clientIP != "" {
		if pod := idx.lookupBySource(dpv2IngressKey{srcIP: q.clientIP, srcPort: q.clientPort, protocol: q.protocol}, q); pod != nil {
			return pod
		}
	}
	if q.serverVMIP != "" && q.serverVMIP != q.clientIP {
		return idx.lookupBySource(dpv2IngressKey{srcIP: q.serverVMIP, srcPort: q.clientPort, protocol: q.protocol}, q)
	}
	return nil
}

func (idx *dpv2IngressPodIndex) lookupBySource(key dpv2IngressKey, q dpv2PodLookupQuery) *k8saudit.ResourceIdentity {
	bucket := idx.entries[key]
	if len(bucket) == 0 {
		return nil
	}
	minTime := q.windowStart.Add(-dpv2MatchWindow)
	maxTime := q.windowEnd.Add(dpv2MatchWindow)
	startIdx := sort.Search(len(bucket), func(i int) bool {
		return !bucket[i].timestamp.Before(minTime)
	})

	var bestPod *k8saudit.ResourceIdentity
	var bestDist time.Duration
	ambiguous := false
	for _, obs := range bucket[startIdx:] {
		if obs.timestamp.After(maxTime) {
			break
		}
		if q.serviceNamespace != "" && obs.pod.Namespace != q.serviceNamespace {
			continue
		}
		dist := timeDistanceToInterval(obs.timestamp, q.windowStart, q.windowEnd)
		switch {
		case bestPod == nil || dist < bestDist:
			bestPod = obs.pod
			bestDist = dist
			ambiguous = false
		case dist == bestDist && (obs.pod.Namespace != bestPod.Namespace || obs.pod.Name != bestPod.Name):
			ambiguous = true
		}
	}
	if ambiguous {
		return nil
	}
	return bestPod
}

func timeDistanceToInterval(ts, start, end time.Time) time.Duration {
	if ts.Before(start) {
		return start.Sub(ts)
	}
	if ts.After(end) {
		return ts.Sub(end)
	}
	return 0
}
