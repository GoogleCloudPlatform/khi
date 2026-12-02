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

package style

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestMustForceConvertSRGBHex verifies sRGB hex conversion and panics on malformed hex inputs.
func TestMustForceConvertSRGBHex(t *testing.T) {
	testCases := []struct {
		name            string
		hex             string
		want            Color
		wantPanicSubstr string
	}{
		// Converts an uppercase 7-char hex string with default opaque alpha.
		{
			name: "valid 7-char hex",
			hex:  "#CC33CC",
			want: Color{R: 204.0 / 255.0, G: 51.0 / 255.0, B: 204.0 / 255.0, A: 1.0},
		},
		// Converts a lowercase 7-char hex string with default opaque alpha.
		{
			name: "valid lowercase 7-char hex",
			hex:  "#cc33cc",
			want: Color{R: 204.0 / 255.0, G: 51.0 / 255.0, B: 204.0 / 255.0, A: 1.0},
		},
		// Converts a 9-char hex string with an explicit alpha channel.
		{
			name: "valid 9-char hex with alpha",
			hex:  "#0000FF80",
			want: Color{R: 0.0, G: 0.0, B: 1.0, A: 128.0 / 255.0},
		},
		// Panics on a 5-char hex string that is shorter than 7 characters.
		{
			name:            "invalid length 5-char",
			hex:             "#FFFF",
			wantPanicSubstr: "invalid hex color length",
		},
		// Panics on a 6-char string without '#' due to invalid length.
		{
			name:            "invalid length 6-char without prefix",
			hex:             "CC33CC",
			wantPanicSubstr: "invalid hex color length",
		},
		// Panics when a 7-char string does not begin with '#'.
		{
			name:            "missing hash prefix 7-char",
			hex:             "0CC33CC",
			wantPanicSubstr: "must start with '#'",
		},
		// Panics when a 9-char string does not begin with '#'.
		{
			name:            "missing hash prefix 9-char",
			hex:             "00000FF80",
			wantPanicSubstr: "must start with '#'",
		},
		// Panics when the red channel contains invalid hex digits.
		{
			name:            "invalid characters",
			hex:             "#GGGGGG",
			wantPanicSubstr: "invalid syntax",
		},
		// Panics when the green channel contains invalid hex digits.
		{
			name:            "invalid green channel characters",
			hex:             "#00GG00",
			wantPanicSubstr: "invalid syntax",
		},
		// Panics when the blue channel contains invalid hex digits.
		{
			name:            "invalid blue channel characters",
			hex:             "#0000GG",
			wantPanicSubstr: "invalid syntax",
		},
		// Panics when the alpha channel contains invalid hex digits.
		{
			name:            "invalid alpha channel characters",
			hex:             "#000000GG",
			wantPanicSubstr: "invalid syntax",
		},
		// Rejects signed negative hex digits instead of producing negative channels.
		{
			name:            "signed negative hex rejected",
			hex:             "#-10000",
			wantPanicSubstr: "invalid syntax",
		},
		// Rejects signed positive hex digits.
		{
			name:            "signed positive hex rejected",
			hex:             "#+F+F+F",
			wantPanicSubstr: "invalid syntax",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var got Color
			gotPanic := capturePanic(func() {
				got = MustForceConvertSRGBHex(tc.hex)
			})

			if (gotPanic != nil) != (tc.wantPanicSubstr != "") {
				t.Fatalf("MustForceConvertSRGBHex(%q) panic = %v, want panic substring %q", tc.hex, gotPanic, tc.wantPanicSubstr)
			}
			if tc.wantPanicSubstr != "" {
				panicMsg := fmt.Sprint(gotPanic)
				if !strings.Contains(panicMsg, tc.wantPanicSubstr) {
					t.Errorf("MustForceConvertSRGBHex(%q) panic = %q, want substring %q", tc.hex, panicMsg, tc.wantPanicSubstr)
				}
				return
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("MustForceConvertSRGBHex(%q) mismatch (-want +got):\n%s", tc.hex, diff)
			}
		})
	}
}

// TestColorVerify verifies channel bounds and NaN/Inf rejection in Color.Verify.
func TestColorVerify(t *testing.T) {
	testCases := []struct {
		name          string
		color         Color
		wantErrSubstr string
	}{
		// Accepts mid-range normalized channel values.
		{
			name:  "valid color",
			color: Color{R: 0.5, G: 0.5, B: 0.5, A: 1.0},
		},
		// Accepts all channels at the inclusive lower bound 0.0.
		{
			name:  "valid lower boundary",
			color: Color{R: 0, G: 0, B: 0, A: 0},
		},
		// Accepts all channels at the inclusive upper bound 1.0.
		{
			name:  "valid upper boundary",
			color: Color{R: 1, G: 1, B: 1, A: 1},
		},
		// Rejects negative R channel.
		{
			name:          "invalid R (negative)",
			color:         Color{R: -0.1, G: 0.5, B: 0.5, A: 1.0},
			wantErrSubstr: "R channel",
		},
		// Rejects R channel above 1.0.
		{
			name:          "invalid R (too high)",
			color:         Color{R: 1.1, G: 0.5, B: 0.5, A: 1.0},
			wantErrSubstr: "R channel",
		},
		// Rejects negative G channel.
		{
			name:          "invalid G (negative)",
			color:         Color{R: 0.5, G: -0.1, B: 0.5, A: 1.0},
			wantErrSubstr: "G channel",
		},
		// Rejects G channel above 1.0.
		{
			name:          "invalid G (too high)",
			color:         Color{R: 0.5, G: 1.1, B: 0.5, A: 1.0},
			wantErrSubstr: "G channel",
		},
		// Rejects negative B channel.
		{
			name:          "invalid B (negative)",
			color:         Color{R: 0.5, G: 0.5, B: -0.1, A: 1.0},
			wantErrSubstr: "B channel",
		},
		// Rejects B channel above 1.0.
		{
			name:          "invalid B (too high)",
			color:         Color{R: 0.5, G: 0.5, B: 1.1, A: 1.0},
			wantErrSubstr: "B channel",
		},
		// Rejects negative A channel.
		{
			name:          "invalid A (negative)",
			color:         Color{R: 0.5, G: 0.5, B: 0.5, A: -0.1},
			wantErrSubstr: "A channel",
		},
		// Rejects A channel above 1.0.
		{
			name:          "invalid A (too high)",
			color:         Color{R: 0.5, G: 0.5, B: 0.5, A: 1.1},
			wantErrSubstr: "A channel",
		},
		// Rejects NaN in R channel.
		{
			name:          "invalid R (NaN)",
			color:         Color{R: float32(math.NaN()), G: 0.5, B: 0.5, A: 1.0},
			wantErrSubstr: "R channel",
		},
		// Rejects NaN in G channel.
		{
			name:          "invalid G (NaN)",
			color:         Color{R: 0.5, G: float32(math.NaN()), B: 0.5, A: 1.0},
			wantErrSubstr: "G channel",
		},
		// Rejects NaN in B channel.
		{
			name:          "invalid B (NaN)",
			color:         Color{R: 0.5, G: 0.5, B: float32(math.NaN()), A: 1.0},
			wantErrSubstr: "B channel",
		},
		// Rejects NaN in A channel.
		{
			name:          "invalid A (NaN)",
			color:         Color{R: 0.5, G: 0.5, B: 0.5, A: float32(math.NaN())},
			wantErrSubstr: "A channel",
		},
		// Rejects positive infinity.
		{
			name:          "invalid R (+Inf)",
			color:         Color{R: float32(math.Inf(1)), G: 0.5, B: 0.5, A: 1.0},
			wantErrSubstr: "R channel",
		},
		// Rejects negative infinity.
		{
			name:          "invalid A (-Inf)",
			color:         Color{R: 0.5, G: 0.5, B: 0.5, A: float32(math.Inf(-1))},
			wantErrSubstr: "A channel",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.color.Verify()

			if tc.wantErrSubstr == "" {
				if err != nil {
					t.Errorf("Color.Verify() unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Color.Verify() = nil, want error containing %q", tc.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("Color.Verify() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

func capturePanic(fn func()) (recovered any) {
	defer func() {
		recovered = recover()
	}()
	fn()
	return nil
}
