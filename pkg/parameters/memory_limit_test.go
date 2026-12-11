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

package parameters

import (
	"errors"
	"math"
	"os"
	"runtime/debug"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func fakeFileReader(files map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		content, ok := files[name]
		if !ok {
			return nil, os.ErrNotExist
		}
		return []byte(content), nil
	}
}

// TestResolveEffectiveMemoryBytes verifies effective memory selection across host RAM, cgroup v1/v2 limits, and GOMEMLIMIT.
func TestResolveEffectiveMemoryBytes(t *testing.T) {
	const (
		mib uint64 = 1024 * 1024
		gib uint64 = 1024 * mib
	)
	hostReadErr := errors.New("host memory unavailable")

	testCases := []struct {
		name      string
		hostBytes uint64
		hostErr   error
		goLimit   int64
		files     map[string]string
		want      uint64
		wantErr   error
	}{
		// Uses host physical RAM when no cgroup files exist and GOMEMLIMIT is unlimited.
		{
			name:      "host memory only when cgroup and GOMEMLIMIT absent",
			hostBytes: 16 * gib,
			goLimit:   math.MaxInt64,
			files:     map[string]string{},
			want:      16 * gib,
		},
		// Picks cgroup v2 memory.max inside a cgroup-namespaced container over much larger node RAM.
		{
			name:      "cgroup v2 container memory.max overrides host RAM",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath:          "0::/\n",
				procSelfMountInfoPath:       "100 99 0:29 /docker/abc /sys/fs/cgroup ro - cgroup2 cgroup2 rw\n",
				"/sys/fs/cgroup/memory.max": "536870912\n",
			},
			want: 512 * mib,
		},
		// Walks cgroup v2 ancestors to apply a tighter pod-level memory.max when container memory.max is max.
		{
			name:      "cgroup v2 walks ancestor hierarchy for tighter parent limit",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath:    "0::/kubepods.slice/pod1/ctr1\n",
				procSelfMountInfoPath: "100 99 0:29 / /sys/fs/cgroup ro - cgroup2 cgroup2 rw\n",
				"/sys/fs/cgroup/kubepods.slice/pod1/ctr1/memory.max": "max\n",
				"/sys/fs/cgroup/kubepods.slice/pod1/memory.max":      "2147483648\n",
				"/sys/fs/cgroup/kubepods.slice/memory.max":           "8589934592\n",
				"/sys/fs/cgroup/memory.max":                          "max\n",
			},
			want: 2 * gib,
		},
		// Prefers a tighter container cgroup v2 memory.max over a larger parent limit and uses the first valid cgroup2 mount.
		{
			name:      "cgroup v2 trims subtree mount root and keeps first mount",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath: "0::/kubepods/pod1/ctr1\n",
				procSelfMountInfoPath: "" +
					"1 2 0:1 / /malformed - cgroup2 cg rw\n" +
					"1 2 0:1 / /ignored rw - cgroup2 cg\n" +
					"10 9 0:29 /kubepods/pod1 /custom/cg2 ro - cgroup2 cgroup2 rw\n" +
					"11 9 0:29 / /second/cg2 ro - cgroup2 cgroup2 rw\n",
				"/malformed/memory.max":       "67108864\n",
				"/custom/cg2/ctr1/memory.max": "1073741824\n",
				"/custom/cg2/memory.max":      "4294967296\n",
				"/second/cg2/memory.max":      "134217728\n",
			},
			want: 1 * gib,
		},
		// Strips exact subtree mount root match in cgroup v2 without stripping sibling prefix paths.
		{
			name:      "cgroup v2 exact mount root match resolves to mount point",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath:       "0::/kubepods/pod1\n",
				procSelfMountInfoPath:    "10 9 0:29 /kubepods/pod1 /custom/cg2 ro - cgroup2 cgroup2 rw\n",
				"/custom/cg2/memory.max": "3221225472\n",
			},
			want: 3 * gib,
		},
		// Does not strip mountRoot when cgroupPath merely shares a non-segment string prefix.
		{
			name:      "cgroup v2 preserves non-segment sibling path prefix",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath:                      "0::/kubepods/pod10\n",
				procSelfMountInfoPath:                   "10 9 0:29 /kubepods/pod1 /custom/cg2 ro - cgroup2 cgroup2 rw\n",
				"/custom/cg2/kubepods/pod10/memory.max": "1610612736\n",
			},
			want: 1536 * mib,
		},
		// Reads cgroup v1 memory.limit_in_bytes from the first memory controller mount and ignores subsequent non-memory controllers.
		{
			name:      "cgroup v1 memory.limit_in_bytes overrides host RAM",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath: "" +
					"4:memory:/kubepods/pod1\n" +
					"1:cpu,cpuacct:/other\n",
				procSelfMountInfoPath: "" +
					"20 19 0:30 / /sys/fs/cgroup/cpu rw - cgroup cgroup rw,cpu\n" +
					"21 19 0:31 / /sys/fs/cgroup/mem1 rw - cgroup cgroup rw,memory\n" +
					"22 19 0:32 / /sys/fs/cgroup/mem2 rw - cgroup cgroup rw,memory\n",
				"/sys/fs/cgroup/mem1/kubepods/pod1/memory.limit_in_bytes": "4294967296\n",
				"/sys/fs/cgroup/mem2/kubepods/pod1/memory.limit_in_bytes": "134217728\n",
			},
			want: 4 * gib,
		},
		// Ignores cgroup v1 unlimited sentinel and applies tighter hierarchical_memory_limit from memory.stat.
		{
			name:      "cgroup v1 hierarchical_memory_limit overrides unlimited limit_in_bytes",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath: "4:cpu,memory:/pod1\n",
				"/sys/fs/cgroup/memory/pod1/memory.limit_in_bytes": "9223372036854771712\n",
				"/sys/fs/cgroup/memory/pod1/memory.stat": "" +
					"cache 1024\n" +
					"hierarchical_memory_limit 2147483648\n" +
					"rss 4096\n",
			},
			want: 2 * gib,
		},
		// Handles hybrid cgroup v1 and v2 mounts by choosing the lowest valid limit across both and ignoring non-zero empty-controller lines.
		{
			name:      "hybrid cgroup v1 and v2 picks lower limit",
			hostBytes: 128 * gib,
			goLimit:   math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath: "" +
					"badline\n" +
					"0::/hybrid\n" +
					"1::/ignored\n" +
					"5:memory:/hybrid\n",
				"/sys/fs/cgroup/hybrid/memory.max":                   "4294967296\n",
				"/sys/fs/cgroup/ignored/memory.max":                  "134217728\n",
				"/sys/fs/cgroup/memory/hybrid/memory.limit_in_bytes": "2147483648\n",
				"/sys/fs/cgroup/memory/hybrid/memory.stat":           "cache 0\n",
			},
			want: 2 * gib,
		},
		// Picks GOMEMLIMIT when lower than both host RAM and container cgroup limit.
		{
			name:      "GOMEMLIMIT overrides larger cgroup and host limits",
			hostBytes: 128 * gib,
			goLimit:   int64(3 * gib),
			files: map[string]string{
				procSelfCgroupPath:          "0::/\n",
				"/sys/fs/cgroup/memory.max": "4294967296\n",
			},
			want: 3 * gib,
		},
		// Keeps host RAM when cgroup limit and GOMEMLIMIT both exceed host physical RAM.
		{
			name:      "host RAM wins when lower than cgroup and GOMEMLIMIT",
			hostBytes: 2 * gib,
			goLimit:   int64(8 * gib),
			files: map[string]string{
				procSelfCgroupPath:          "0::/\n",
				"/sys/fs/cgroup/memory.max": "4294967296\n",
			},
			want: 2 * gib,
		},
		// Ignores zero, invalid, and threshold-or-greater cgroup values and non-positive GOMEMLIMIT values.
		{
			name:      "ignores invalid zero and unlimited sentinel values",
			hostBytes: 8 * gib,
			goLimit:   0,
			files: map[string]string{
				procSelfCgroupPath:              "0::/sub\n",
				"/sys/fs/cgroup/sub/memory.max": "0\n",
				"/sys/fs/cgroup/memory.max":     "4611686018427387904\n",
			},
			want: 8 * gib,
		},
		// Ignores cgroup entries with no v2 or memory controller and falls back to host RAM.
		{
			name:      "cgroup without memory or v2 entry falls back to host RAM",
			hostBytes: 8 * gib,
			goLimit:   -1,
			files: map[string]string{
				procSelfCgroupPath: "2:cpu,cpuacct:/work\n",
			},
			want: 8 * gib,
		},
		// Succeeds with container cgroup limit even when host virtual memory detection fails.
		{
			name:    "cgroup limit succeeds when host detection fails",
			hostErr: hostReadErr,
			goLimit: math.MaxInt64,
			files: map[string]string{
				procSelfCgroupPath:          "0::/\n",
				"/sys/fs/cgroup/memory.max": "536870912\n",
			},
			want: 512 * mib,
		},
		// Succeeds with GOMEMLIMIT even when both host detection and cgroup detection fail.
		{
			name:    "GOMEMLIMIT succeeds when host and cgroup detection fail",
			hostErr: hostReadErr,
			goLimit: int64(512 * mib),
			files:   map[string]string{},
			want:    512 * mib,
		},
		// Returns the host detection error when no memory source provides a positive limit.
		{
			name:    "returns host error when all sources fail",
			hostErr: hostReadErr,
			goLimit: math.MaxInt64,
			files:   map[string]string{},
			wantErr: hostReadErr,
		},
		// Returns zero without error when host reports zero bytes and no other limits exist.
		{
			name:      "returns zero without error when host reports zero and no limits exist",
			hostBytes: 0,
			goLimit:   math.MaxInt64,
			files:     map[string]string{},
			want:      0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			sources := memoryLimitSources{
				readHostMemory: func() (uint64, error) {
					return tc.hostBytes, tc.hostErr
				},
				readGoMemLimit: func() int64 {
					return tc.goLimit
				},
				readFile: fakeFileReader(tc.files),
			}
			got, err := resolveEffectiveMemoryBytes(sources)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("resolveEffectiveMemoryBytes() error = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("resolveEffectiveMemoryBytes() = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestParseCgroupMemoryValueBoundaries verifies boundary values around zero and cgroupUnlimitedThreshold.
func TestParseCgroupMemoryValueBoundaries(t *testing.T) {
	testCases := []struct {
		name string
		raw  string
		want uint64
	}{
		// Accepts 1 byte as the smallest positive cgroup memory value.
		{
			name: "smallest positive value",
			raw:  "1\n",
			want: 1,
		},
		// Accepts cgroupUnlimitedThreshold - 1 as the largest finite cgroup memory value.
		{
			name: "largest finite value below sentinel threshold",
			raw:  "4611686018427387903\n",
			want: cgroupUnlimitedThreshold - 1,
		},
		// Rejects cgroupUnlimitedThreshold as an unlimited sentinel.
		{
			name: "exact sentinel threshold rejected",
			raw:  "4611686018427387904\n",
			want: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseCgroupMemoryValue(tc.raw)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("parseCgroupMemoryValue(%q) value mismatch (-want +got)\n%s", tc.raw, diff)
			}
		})
	}
}

// TestDetectEffectiveMemoryBytesRespectsRuntimeGoMemLimit verifies the real default detector honors runtime debug.SetMemoryLimit.
func TestDetectEffectiveMemoryBytesRespectsRuntimeGoMemLimit(t *testing.T) {
	const limitBytes int64 = 512 * 1024 * 1024
	prevLimit := debug.SetMemoryLimit(limitBytes)
	t.Cleanup(func() {
		debug.SetMemoryLimit(prevLimit)
	})

	got, err := detectEffectiveMemoryBytes()
	if err != nil {
		t.Fatalf("detectEffectiveMemoryBytes() failed: %v", err)
	}
	if got == 0 || got > uint64(limitBytes) {
		t.Errorf("detectEffectiveMemoryBytes() = %d, want in (0, %d]", got, limitBytes)
	}
}
