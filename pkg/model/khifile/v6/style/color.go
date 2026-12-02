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
	"strconv"

	"google.golang.org/protobuf/proto"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

// ColorWhite represents the white color (1.0, 1.0, 1.0, 1.0).
var ColorWhite = Color{R: 1, G: 1, B: 1, A: 1}

// ColorBlack represents the black color (0.0, 0.0, 0.0, 1.0).
var ColorBlack = Color{R: 0, G: 0, B: 0, A: 1}

// Color represents a color with high dynamic range (HDR) capabilities.
type Color struct {
	// R is the red channel component in [0.0, 1.0].
	R float32
	// G is the green channel component in [0.0, 1.0].
	G float32
	// B is the blue channel component in [0.0, 1.0].
	B float32
	// A is the alpha channel component in [0.0, 1.0].
	A float32
}

// MustForceConvertSRGBHex converts an sRGB hex color string to a Color.
//
// Deprecated: The timeline style uses the display-p3 color space. Directly mapping sRGB
// hex values to the 0.0-1.0 range in display-p3 is mathematically incorrect.
// Ideally, you should define a Color struct directly with proper display-p3 values.
func MustForceConvertSRGBHex(hex string) Color {
	if len(hex) != 7 && len(hex) != 9 {
		panic("invalid hex color length: " + hex)
	}
	if hex[0] != '#' {
		panic("invalid hex color format (must start with '#'): " + hex)
	}
	red := parseHexChannel(hex[1:3])
	green := parseHexChannel(hex[3:5])
	blue := parseHexChannel(hex[5:7])
	alpha := float32(1.0)
	if len(hex) == 9 {
		alpha = parseHexChannel(hex[7:9])
	}
	return Color{
		R: red,
		G: green,
		B: blue,
		A: alpha,
	}
}

// Verify checks that R, G, B, and A are finite values within [0.0, 1.0].
// Verify returns an error if any channel is NaN, infinite, or outside [0.0, 1.0].
func (c Color) Verify() error {
	if !isValidChannel(c.R) {
		return fmt.Errorf("R channel %f is out of range [0, 1]", c.R)
	}
	if !isValidChannel(c.G) {
		return fmt.Errorf("G channel %f is out of range [0, 1]", c.G)
	}
	if !isValidChannel(c.B) {
		return fmt.Errorf("B channel %f is out of range [0, 1]", c.B)
	}
	if !isValidChannel(c.A) {
		return fmt.Errorf("A channel %f is out of range [0, 1]", c.A)
	}
	return nil
}

func (c Color) toProto() *pb.HDRColor4 {
	return &pb.HDRColor4{
		R: proto.Float32(c.R),
		G: proto.Float32(c.G),
		B: proto.Float32(c.B),
		A: proto.Float32(c.A),
	}
}

func parseHexChannel(pair string) float32 {
	// ParseUint rejects '+'/'-' prefixes and bounds each channel to [0, 255].
	parsed, err := strconv.ParseUint(pair, 16, 8)
	if err != nil {
		panic(err)
	}
	return float32(parsed) / 255.0
}

// isValidChannel rejects NaN and Inf because IEEE 754 comparisons with NaN always return false.
func isValidChannel(channel float32) bool {
	return channel >= 0 && channel <= 1
}
