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

package workbench

import (
	"strings"
	"time"
	"unicode/utf8"
)

type parsedTimestamp struct {
	full      time.Time
	isFull    bool
	timeOfDay time.Duration
}

func parseTimestamp(text string) (parsedTimestamp, bool) {
	if ts, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return parsedTimestamp{
			full:   ts.UTC(),
			isFull: true,
		}, true
	}
	return parseUTCTimeOfDay(text)
}

func parseUTCTimeOfDay(text string) (parsedTimestamp, bool) {
	var clock string
	switch {
	case strings.HasSuffix(text, "Z"):
		clock = strings.TrimSuffix(text, "Z")
	case strings.HasSuffix(text, " UTC"):
		clock = strings.TrimSuffix(text, " UTC")
	default:
		return parsedTimestamp{}, false
	}

	if len(clock) < 5 || clock[2] != ':' {
		return parsedTimestamp{}, false
	}
	hour, ok := parseTwoDigits(clock[0:2], 23)
	if !ok {
		return parsedTimestamp{}, false
	}
	minute, ok := parseTwoDigits(clock[3:5], 59)
	if !ok {
		return parsedTimestamp{}, false
	}

	second, nsec, ok := parseClockSecondsAndNanos(clock[5:])
	if !ok {
		return parsedTimestamp{}, false
	}

	tod := time.Duration(hour)*time.Hour +
		time.Duration(minute)*time.Minute +
		time.Duration(second)*time.Second +
		time.Duration(nsec)
	return parsedTimestamp{timeOfDay: tod}, true
}

func parseClockSecondsAndNanos(rest string) (int, int, bool) {
	if rest == "" {
		return 0, 0, true
	}
	if len(rest) < 3 || rest[0] != ':' {
		return 0, 0, false
	}
	second, ok := parseTwoDigits(rest[1:3], 59)
	if !ok {
		return 0, 0, false
	}
	fracPart := rest[3:]
	if fracPart == "" {
		return second, 0, true
	}
	if fracPart[0] != '.' {
		return 0, 0, false
	}
	nsec, ok := parseFractionalNanos(fracPart[1:])
	if !ok {
		return 0, 0, false
	}
	return second, nsec, true
}

func parseTwoDigits(s string, maxVal int) (int, bool) {
	d0 := int(s[0]) - '0'
	d1 := int(s[1]) - '0'
	if d0 < 0 || d1 < 0 || d1 > 9 {
		return 0, false
	}
	v := d0*10 + d1
	if v > maxVal {
		return 0, false
	}
	return v, true
}

func parseFractionalNanos(frac string) (int, bool) {
	if len(frac) == 0 || len(frac) > 9 {
		return 0, false
	}
	nsec := 0
	for i := 0; i < len(frac); i++ {
		if frac[i] < '0' || frac[i] > '9' {
			return 0, false
		}
		nsec = nsec*10 + int(frac[i]-'0')
	}
	for i := len(frac); i < 9; i++ {
		nsec *= 10
	}
	return nsec, true
}

func parseTimeRange(text string) (parsedTimestamp, parsedTimestamp, bool) {
	rawLeft, rawRight, ok := splitSingleRange(text)
	if !ok {
		return parsedTimestamp{}, parsedTimestamp{}, false
	}
	left := strings.TrimSuffix(rawLeft, " ")
	right := strings.TrimPrefix(rawRight, " ")
	leftTS, okL := parseTimestamp(left)
	if !okL {
		return parsedTimestamp{}, parsedTimestamp{}, false
	}
	rightTS, okR := parseTimestamp(right)
	if !okR {
		return parsedTimestamp{}, parsedTimestamp{}, false
	}
	return leftTS, rightTS, true
}

func splitSingleRange(text string) (string, string, bool) {
	sepStart := -1
	sepEnd := -1
	for idx, r := range text {
		if r != '–' && r != '—' && r != '〜' {
			continue
		}
		if sepStart >= 0 {
			return "", "", false
		}
		sepStart = idx
		sepEnd = idx + utf8.RuneLen(r)
	}
	if sepStart < 0 {
		return "", "", false
	}
	return text[:sepStart], text[sepEnd:], true
}

func inAnyTimeRange(ts parsedTimestamp, ranges []TimeRange) bool {
	for _, r := range ranges {
		if inTimeRange(ts, r) {
			return true
		}
	}
	return false
}

func inTimeRange(ts parsedTimestamp, r TimeRange) bool {
	if r.Start.IsZero() || r.End.IsZero() {
		return false
	}
	start := r.Start.UTC()
	end := r.End.UTC()
	if ts.isFull {
		return !ts.full.Before(start) && !ts.full.After(end)
	}
	startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	cand1 := startDay.Add(ts.timeOfDay)
	if !cand1.Before(start) && !cand1.After(end) {
		return true
	}
	cand2 := startDay.Add(24 * time.Hour).Add(ts.timeOfDay)
	return !cand2.Before(start) && !cand2.After(end)
}
