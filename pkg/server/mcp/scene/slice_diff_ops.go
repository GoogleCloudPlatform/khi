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

package scene

import "github.com/GoogleCloudPlatform/khi/pkg/server/workbench"

func buildSelectedLineRoles(totalLines int, sels []yamlLineSelection, highlights map[int][]byteSpan) []sliceLineRole {
	if len(sels) == 0 {
		return nil
	}
	roles := make([]sliceLineRole, totalLines)
	applySelectionsToRoles(roles, sels, highlights)
	return roles
}

func applySelectionsToRoles(roles []sliceLineRole, sels []yamlLineSelection, highlights map[int][]byteSpan) {
	for _, s := range sels {
		applySingleSelectionToRoles(roles, s, highlights)
	}
}

func applySingleSelectionToRoles(roles []sliceLineRole, s yamlLineSelection, highlights map[int][]byteSpan) {
	totalLines := len(roles)
	lo := clampInt(s.startLine-1, 0, totalLines-1)
	hi := clampInt(s.endLine-1, lo, totalLines-1)
	for line := lo; line <= hi; line++ {
		roles[line] = lineRoleSelected
	}
	markAncestorRoleLines(roles, s.leadingAncestorLines, lineRoleLeadingAncestor)
	markAncestorRoleLines(roles, s.trailingAncestorLines, lineRoleTrailingAncestor)
	if s.highlightLine != 0 {
		hlIdx := s.highlightLine - 1
		highlights[hlIdx] = append(highlights[hlIdx], s.highlightSpan)
	}
}

func markAncestorRoleLines(roles []sliceLineRole, lines []int, role sliceLineRole) {
	for _, line := range lines {
		roles[line-1] = max(roles[line-1], role)
	}
}

func markMatchingDiffOps(ops []workbench.DiffOp, oldRoles, newRoles, opRoles []sliceLineRole) {
	for i, op := range ops {
		if role := diffOpRole(op, oldRoles, newRoles); role != lineRoleNone {
			opRoles[i] = max(opRoles[i], role)
		}
	}
}

func diffOpRole(op workbench.DiffOp, oldRoles, newRoles []sliceLineRole) sliceLineRole {
	switch op.Kind {
	case workbench.DiffOpDelete:
		return roleAtLine(oldRoles, op.OldPos)
	case workbench.DiffOpInsert:
		return roleAtLine(newRoles, op.NewPos)
	default:
		return equalDiffOpRole(oldRoles, newRoles, op.OldPos, op.NewPos)
	}
}

func roleAtLine(roles []sliceLineRole, pos int) sliceLineRole {
	if len(roles) == 0 {
		return lineRoleNone
	}
	return roles[pos]
}

func equalDiffOpRole(oldRoles, newRoles []sliceLineRole, oldPos, newPos int) sliceLineRole {
	if len(oldRoles) == 0 {
		return roleAtLine(newRoles, newPos)
	}
	if len(newRoles) == 0 {
		return oldRoles[oldPos]
	}
	oldRole := oldRoles[oldPos]
	newRole := newRoles[newPos]
	if oldRole == lineRoleNone || newRole == lineRoleNone {
		return lineRoleNone
	}
	return max(oldRole, newRole)
}

// groupSelectedReplacementPairs keeps paired retained '-' and '+' sub-runs adjacent within multi-line replacement blocks
// so unselected sibling changes in the same block fold into leading/interior/trailing omitted counts rather than splitting '-/+'.
func groupSelectedReplacementPairs(ops []workbench.DiffOp, roles []sliceLineRole) ([]workbench.DiffOp, []sliceLineRole) {
	outOps := make([]workbench.DiffOp, 0, len(ops))
	outRoles := make([]sliceLineRole, 0, len(roles))

	i := 0
	for i < len(ops) {
		if ops[i].Kind != workbench.DiffOpDelete {
			outOps = append(outOps, ops[i])
			outRoles = append(outRoles, roles[i])
			i++
			continue
		}
		delStart := i
		for i < len(ops) && ops[i].Kind == workbench.DiffOpDelete {
			i++
		}
		insStart := i
		for i < len(ops) && ops[i].Kind == workbench.DiffOpInsert {
			i++
		}
		if insStart == i {
			outOps = append(outOps, ops[delStart:i]...)
			outRoles = append(outRoles, roles[delStart:i]...)
			continue
		}
		groupedOps, groupedRoles := reorderReplacementBlock(ops[delStart:i], roles[delStart:i], insStart-delStart)
		outOps = append(outOps, groupedOps...)
		outRoles = append(outRoles, groupedRoles...)
	}

	return outOps, outRoles
}

func reorderReplacementBlock(blockOps []workbench.DiffOp, blockRoles []sliceLineRole, delCount int) ([]workbench.DiffOp, []sliceLineRole) {
	delRuns := collectSelectedRuns(blockRoles, 0, delCount)
	insRuns := collectSelectedRuns(blockRoles, delCount, len(blockOps))
	if len(delRuns) == 0 || len(delRuns) != len(insRuns) {
		return blockOps, blockRoles
	}

	outOps := make([]workbench.DiffOp, 0, len(blockOps))
	outRoles := make([]sliceLineRole, 0, len(blockRoles))
	appendSlice := func(lo, hi int) {
		outOps = append(outOps, blockOps[lo:hi]...)
		outRoles = append(outRoles, blockRoles[lo:hi]...)
	}

	// Leading unselected '-' and '+' ops before the first selected pair.
	appendSlice(0, delRuns[0].start)
	appendSlice(delCount, insRuns[0].start)

	for k := range delRuns {
		if k > 0 {
			// Interior unselected '-' and '+' ops between pair k-1 and pair k.
			appendSlice(delRuns[k-1].end, delRuns[k].start)
			appendSlice(insRuns[k-1].end, insRuns[k].start)
		}
		appendSlice(delRuns[k].start, delRuns[k].end)
		appendSlice(insRuns[k].start, insRuns[k].end)
	}

	// Trailing unselected '-' and '+' ops after the last selected pair.
	lastK := len(delRuns) - 1
	appendSlice(delRuns[lastK].end, delCount)
	appendSlice(insRuns[lastK].end, len(blockOps))
	return outOps, outRoles
}

func collectSelectedRuns(roles []sliceLineRole, lo, hi int) []lineInterval {
	var runs []lineInterval
	runStart := -1
	for i := lo; i < hi; i++ {
		if roles[i] != lineRoleNone {
			if runStart < 0 {
				runStart = i
			}
		} else if runStart >= 0 {
			runs = append(runs, lineInterval{start: runStart, end: i})
			runStart = -1
		}
	}
	if runStart >= 0 {
		runs = append(runs, lineInterval{start: runStart, end: hi})
	}
	return runs
}
