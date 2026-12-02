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

package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/gotestutil"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/tscheck"
)

func appendTSReports(ctx context.Context, req checkStagesRequest, penv pipelineEnv, reports *[]*rule.Report) error {
	runDynamic := shouldRunTS(req.flags, req.speed, req.filter, req.diffRes)
	if shouldRunTSFastStyle(req.flags, req.speed, req.filter, req.diffRes) {
		styleRep, err := executeTSFastStyle(ctx, penv)
		if err != nil {
			return err
		}
		if len(styleRep.Findings) > 0 || !runDynamic {
			*reports = append(*reports, styleRep)
		}
	}
	if runDynamic {
		tsRep, err := executeTSPipeline(ctx, penv, req.filter)
		if err != nil {
			return err
		}
		*reports = append(*reports, tsRep)
	}
	return nil
}

func shouldRunTSFastStyle(flags cliFlags, speed rule.Speed, filter rule.Filter, diffRes gotestutil.DiffResult) bool {
	if flags.lang != "ts" && flags.lang != "all" {
		return false
	}
	return speed.IncludesFast() && filter.IncludesMust() && len(diffRes.TSChangedTestLines) > 0
}

func executeTSFastStyle(ctx context.Context, penv pipelineEnv) (*rule.Report, error) {
	return tscheck.EvaluateSpecStyle(tscheck.SpecStyleOptions{
		BaseLabel:              penv.diffRes.BaseLabel,
		ChangedTestLinesByFile: penv.diffRes.TSChangedTestLines,
		ReadTargetFile: func(relPath string) ([]byte, error) {
			return os.ReadFile(filepath.Join(penv.repoRoot, filepath.FromSlash(relPath)))
		},
		ReadBaseFile: func(relPath string) ([]byte, bool, error) {
			return gotestutil.ReadBaseFile(ctx, penv.repoRoot, penv.diffRes, relPath)
		},
	})
}
