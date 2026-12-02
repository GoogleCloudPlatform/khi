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

package tscheck

import (
	"errors"
	"fmt"
	"os"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// SpecStyleOptions configures fast static style evaluation for changed TypeScript spec files.
type SpecStyleOptions struct {
	// BaseLabel describes the base VCS revision used for differential comparison.
	BaseLabel string
	// ChangedTestLinesByFile maps changed TypeScript spec file paths to modified 1-based line sets.
	ChangedTestLinesByFile map[string]map[int]struct{}
	// ReadTargetFile reads raw source bytes for a target working-tree spec file.
	ReadTargetFile func(relPath string) ([]byte, error)
	// ReadBaseFile reads raw source bytes for a base-revision spec file.
	ReadBaseFile func(relPath string) ([]byte, bool, error)
}

// EvaluateSpecStyle checks changed TypeScript spec files for standalone AAA phase-label comments using a no-worsening ratchet.
func EvaluateSpecStyle(opts SpecStyleOptions) (*rule.Report, error) {
	specFiles := sortedTSSpecFiles(opts.ChangedTestLinesByFile)
	rep := &rule.Report{
		Language:         "TypeScript",
		BaseLabel:        opts.BaseLabel,
		FastMode:         true,
		TestFilesChanged: len(specFiles),
	}
	for _, relPath := range specFiles {
		finding, err := evaluateSingleTSSpecStyle(relPath, opts)
		if err != nil {
			return nil, err
		}
		if finding != nil {
			rep.Findings = append(rep.Findings, *finding)
		}
	}
	sortTSFindings(rep)
	return rep, nil
}

func evaluateSingleTSSpecStyle(relPath string, opts SpecStyleOptions) (*rule.Finding, error) {
	src, err := opts.ReadTargetFile(relPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read %s: %w", relPath, err)
	}
	afterLines := detectTSAAAPhaseCommentLines(src)
	if len(afterLines) == 0 {
		return nil, nil
	}
	before, hasBase, err := countBaseTSAAAPhaseComments(relPath, opts.ReadBaseFile)
	if err != nil {
		return nil, err
	}
	sample := rule.Sample{
		After:     len(afterLines),
		Limit:     0,
		Before:    before,
		HasBefore: hasBase,
	}
	kind := rule.ClassifyRatchet(sample)
	if kind == rule.ViolationNone {
		return nil, nil
	}
	return buildTSAAAFinding(relPath, kind, sample, afterLines), nil
}

func countBaseTSAAAPhaseComments(relPath string, readBase func(string) ([]byte, bool, error)) (int, bool, error) {
	if readBase == nil {
		return 0, false, nil
	}
	baseSrc, exists, err := readBase(relPath)
	if err != nil {
		return 0, false, fmt.Errorf("failed to read base %s: %w", relPath, err)
	}
	if !exists {
		return 0, false, nil
	}
	return len(detectTSAAAPhaseCommentLines(baseSrc)), true, nil
}

func buildTSAAAFinding(relPath string, kind rule.ViolationKind, sample rule.Sample, lines []int) *rule.Finding {
	detail := rule.AAAPhaseCommentReason
	if len(lines) > 1 {
		detail = fmt.Sprintf("%s (+%d more occurrence(s) in file)", rule.AAAPhaseCommentReason, len(lines)-1)
	}
	hotspots := make([]rule.Hotspot, 0, len(lines))
	for _, ln := range lines {
		hotspots = append(hotspots, rule.Hotspot{
			Line:    ln,
			Delta:   1,
			Summary: rule.AAAPhaseCommentReason,
		})
	}
	return &rule.Finding{
		Rule:      rule.RuleAAAPhaseComment,
		Kind:      kind,
		File:      relPath,
		Line:      lines[0],
		EndLine:   lines[0],
		Subject:   "<file>",
		Before:    sample.Before,
		HasBefore: sample.HasBefore,
		After:     sample.After,
		Limit:     sample.Limit,
		Detail:    detail,
		Hotspots:  hotspots,
	}
}

func detectTSAAAPhaseCommentLines(src []byte) []int {
	comments := scanTSComments(src)
	var lines []int
	for i, comment := range comments {
		if comment.braceDepth == 0 || isGroupedFullLineComment(comments, i) {
			continue
		}
		if rule.IsStandaloneAAAPhaseComment(comment.text) {
			lines = append(lines, comment.line)
		}
	}
	return lines
}

func isGroupedFullLineComment(comments []tsScannedComment, idx int) bool {
	cur := comments[idx]
	if !cur.isLine || cur.hasCodeBefore {
		return false
	}
	if idx > 0 && isFullLineCommentAt(comments[idx-1], cur.line-1) {
		return true
	}
	return idx+1 < len(comments) && isFullLineCommentAt(comments[idx+1], cur.line+1)
}

func isFullLineCommentAt(comment tsScannedComment, line int) bool {
	return comment.isLine && !comment.hasCodeBefore && comment.line == line
}
