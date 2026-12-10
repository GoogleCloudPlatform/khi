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
	"math"
	"os"
	"path"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v3/mem"
)

const (
	// cgroupUnlimitedThreshold filters Linux cgroup v1 unlimited sentinels (page-aligned MaxInt64, ~8 EiB) regardless of page size.
	cgroupUnlimitedThreshold uint64 = 1 << 62
	procSelfCgroupPath              = "/proc/self/cgroup"
	procSelfMountInfoPath           = "/proc/self/mountinfo"
	defaultCgroupV2Mount            = "/sys/fs/cgroup"
	defaultCgroupV1MemMount         = "/sys/fs/cgroup/memory"
)

type memoryLimitSources struct {
	readHostMemory func() (uint64, error)
	readGoMemLimit func() int64
	readFile       func(string) ([]byte, error)
}

type cgroupMount struct {
	root       string
	mountPoint string
}

func defaultMemoryLimitSources() memoryLimitSources {
	return memoryLimitSources{
		readHostMemory: readHostMemoryBytes,
		readGoMemLimit: func() int64 {
			return debug.SetMemoryLimit(-1)
		},
		readFile: os.ReadFile,
	}
}

func readHostMemoryBytes() (uint64, error) {
	v, err := mem.VirtualMemory()
	if err != nil {
		return 0, err
	}
	return v.Total, nil
}

func detectEffectiveMemoryBytes() (uint64, error) {
	return resolveEffectiveMemoryBytes(defaultMemoryLimitSources())
}

func resolveEffectiveMemoryBytes(sources memoryLimitSources) (uint64, error) {
	var effective uint64
	hostBytes, hostErr := sources.readHostMemory()
	if hostErr == nil {
		effective = minPositiveUint64(effective, hostBytes)
	}
	effective = minPositiveUint64(effective, detectCgroupMemoryLimitBytes(sources.readFile))
	if goLimit := sources.readGoMemLimit(); goLimit > 0 && goLimit < math.MaxInt64 {
		effective = minPositiveUint64(effective, uint64(goLimit))
	}
	if effective > 0 {
		return effective, nil
	}
	return 0, hostErr
}

func detectCgroupMemoryLimitBytes(readFile func(string) ([]byte, error)) uint64 {
	cgroupData, err := readFile(procSelfCgroupPath)
	if err != nil {
		return 0
	}
	v2Path, v1MemPath := parseProcSelfCgroup(string(cgroupData))
	if v2Path == "" && v1MemPath == "" {
		return 0
	}
	mountInfoData, _ := readFile(procSelfMountInfoPath)
	v2Mount, v1Mount := parseCgroupMounts(string(mountInfoData))

	var limit uint64
	if v2Path != "" {
		limit = minPositiveUint64(limit, readCgroupV2MemoryLimitBytes(readFile, v2Mount, v2Path))
	}
	if v1MemPath != "" {
		limit = minPositiveUint64(limit, readCgroupV1MemoryLimitBytes(readFile, v1Mount, v1MemPath))
	}
	return limit
}

func parseProcSelfCgroup(content string) (v2Path string, v1MemPath string) {
	for line := range strings.SplitSeq(content, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[0] == "0" && parts[1] == "" {
			v2Path = parts[2]
		} else if hasCommaToken(parts[1], "memory") {
			v1MemPath = parts[2]
		}
	}
	return v2Path, v1MemPath
}

func parseCgroupMounts(content string) (v2Mount cgroupMount, v1Mount cgroupMount) {
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		sepIdx := slices.Index(fields, "-")
		if sepIdx < 6 || sepIdx+3 >= len(fields) {
			continue
		}
		fsType := fields[sepIdx+1]
		if fsType == "cgroup2" && v2Mount.mountPoint == "" {
			v2Mount = cgroupMount{root: fields[3], mountPoint: fields[4]}
		} else if fsType == "cgroup" && v1Mount.mountPoint == "" && hasCommaToken(fields[sepIdx+3], "memory") {
			v1Mount = cgroupMount{root: fields[3], mountPoint: fields[4]}
		}
	}
	if v2Mount.mountPoint == "" {
		v2Mount = cgroupMount{root: "/", mountPoint: defaultCgroupV2Mount}
	}
	if v1Mount.mountPoint == "" {
		v1Mount = cgroupMount{root: "/", mountPoint: defaultCgroupV1MemMount}
	}
	return v2Mount, v1Mount
}

func readCgroupV2MemoryLimitBytes(readFile func(string) ([]byte, error), mount cgroupMount, cgPath string) uint64 {
	rel := relativeCgroupPath(mount.root, cgPath)
	var limit uint64
	for {
		dir := path.Join(mount.mountPoint, rel)
		if data, err := readFile(path.Join(dir, "memory.max")); err == nil {
			limit = minPositiveUint64(limit, parseCgroupMemoryValue(string(data)))
		}
		if rel == "/" {
			break
		}
		rel = path.Dir(rel)
	}
	return limit
}

func readCgroupV1MemoryLimitBytes(readFile func(string) ([]byte, error), mount cgroupMount, cgPath string) uint64 {
	dir := path.Join(mount.mountPoint, relativeCgroupPath(mount.root, cgPath))
	var limit uint64
	if data, err := readFile(path.Join(dir, "memory.limit_in_bytes")); err == nil {
		limit = minPositiveUint64(limit, parseCgroupMemoryValue(string(data)))
	}
	if data, err := readFile(path.Join(dir, "memory.stat")); err == nil {
		limit = minPositiveUint64(limit, parseHierarchicalMemoryLimit(string(data)))
	}
	return limit
}

func relativeCgroupPath(mountRoot, cgroupPath string) string {
	cleanRoot := path.Clean("/" + mountRoot)
	cleanPath := path.Clean("/" + cgroupPath)
	if cleanPath == cleanRoot {
		return "/"
	}
	if strings.HasPrefix(cleanPath, cleanRoot+"/") {
		return cleanPath[len(cleanRoot):]
	}
	return cleanPath
}

func parseCgroupMemoryValue(raw string) uint64 {
	v, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil || v >= cgroupUnlimitedThreshold {
		return 0
	}
	return v
}

func parseHierarchicalMemoryLimit(raw string) uint64 {
	for line := range strings.SplitSeq(raw, "\n") {
		if val, ok := strings.CutPrefix(strings.TrimSpace(line), "hierarchical_memory_limit "); ok {
			return parseCgroupMemoryValue(val)
		}
	}
	return 0
}

func hasCommaToken(list, target string) bool {
	for token := range strings.SplitSeq(list, ",") {
		if token == target {
			return true
		}
	}
	return false
}

func minPositiveUint64(current, candidate uint64) uint64 {
	if candidate == 0 {
		return current
	}
	if current == 0 || candidate < current {
		return candidate
	}
	return current
}
