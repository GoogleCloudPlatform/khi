/**
 * Copyright 2026 Google LLC
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

/**
 * RGB color in HDR color space.
 * All elements must be in [0, 1].
 */
type HDRColor3 = [number, number, number];

/**
 * RGBA color in HDR color space.
 * All elements must be in [0, 1].
 */
export type HDRColor4 = [number, number, number, number];

/**
 * Row-major matrix converting linear-light sRGB to linear-light Display-P3 (both D65).
 * Derived from the CSS Color Module Level 4 sRGB and Display-P3 to XYZ matrices.
 */
const LINEAR_SRGB_TO_LINEAR_DISPLAY_P3 = [
  [0.8224619687143625, 0.17753803128563794, 0],
  [0.033194198850961525, 0.9668058011490382, 0],
  [0.017082630721120033, 0.07239744066396349, 0.9105199286149166],
] as const;

/**
 * Decodes a gamma-encoded sRGB or Display-P3 channel into linear light.
 * Display-P3 reuses the sRGB transfer function.
 */
function decodeSRGBTransfer(encoded: number): number {
  return encoded <= 0.04045
    ? encoded / 12.92
    : Math.pow((encoded + 0.055) / 1.055, 2.4);
}

/**
 * Encodes a linear-light channel with the sRGB transfer function shared by Display-P3.
 */
function encodeSRGBTransfer(linear: number): number {
  return linear <= 0.0031308
    ? linear * 12.92
    : 1.055 * Math.pow(linear, 1 / 2.4) - 0.055;
}

/**
 * Utility class for converting colors and time between different formats for the renderer.
 */
export class RendererConvertUtil {
  /**
   * Convert hex RGB color to RGB.
   * Note that color space on the canvas is Display-P3 in KHI.
   * Giving sRGB hex color string will result in oversaturated colors.
   * @param hex Hex RGB color string (e.g., "#FF0000").
   * @deprecated this must be replaced with a raw HDRColor4 instead of converting sRGB color to HDRColor4 in long term.
   * @returns RGB color array ([r, g, b]).
   */
  public static hexSRGBToHDRColor(hex: string): HDRColor4 {
    if (!hex.startsWith('#')) {
      throw new Error(`Hex string must start with '#': ${hex}`);
    }
    const r = parseInt(hex.substring(1, 3), 16);
    const g = parseInt(hex.substring(3, 5), 16);
    const b = parseInt(hex.substring(5, 7), 16);
    if (hex.length === 7) {
      return [r / 255, g / 255, b / 255, 1];
    }
    const a = parseInt(hex.substring(7, 9), 16);
    return [r / 255, g / 255, b / 255, a / 255];
  }

  /**
   * Converts an 8-bit sRGB color (the channels of a CSS `rgba()` value) to an HDRColor4 in Display-P3.
   * Unlike hexSRGBToHDRColor, this performs the gamut conversion the browser applies when it paints an sRGB CSS color
   * onto a Display-P3 surface, so the result matches the CSS color on screen.
   * @param r Red channel in [0, 255].
   * @param g Green channel in [0, 255].
   * @param b Blue channel in [0, 255].
   * @param alpha Alpha in [0, 1], passed through unchanged.
   * @returns Display-P3 RGBA color with each element in [0, 1].
   */
  public static srgbToDisplayP3(
    r: number,
    g: number,
    b: number,
    alpha: number,
  ): HDRColor4 {
    const linear = [r, g, b].map((channel) =>
      decodeSRGBTransfer(channel / 255),
    );
    const [pr, pg, pb] = LINEAR_SRGB_TO_LINEAR_DISPLAY_P3.map((row) => {
      const value =
        row[0] * linear[0] + row[1] * linear[1] + row[2] * linear[2];
      return Math.min(1, Math.max(0, encodeSRGBTransfer(value)));
    });
    return [pr, pg, pb, alpha];
  }

  /**
   * Convert HDR RGB color to CSS color string.
   * @param color HDR RGB color array ([r, g, b, a] or [r, g, b]). All elements must be in [0, 1].
   * @returns CSS color string (e.g., "color(in display-p3 1 0 0 / 1)").
   */
  public static hdrColorToCSSColor(color: HDRColor4 | HDRColor3): string {
    const r = color[0];
    const g = color[1];
    const b = color[2];
    const a = color.length === 4 ? color[3] : 1;
    return `color(display-p3 ${r} ${g} ${b} / ${a})`;
  }

  /**
   * Convert HDR RGB color to CSS color string with alpha.
   * @param color HDR RGB color array ([r, g, b]). All elements must be in [0, 1].
   * @param alpha Alpha value (0-1).
   * @returns CSS color string (e.g., "color(in display-p3 1 0 0 / 1)").
   */
  public static hdrColorToCSSColorWithAlpha(
    color: HDRColor3 | HDRColor4,
    alpha: number,
  ): string {
    const r = color[0];
    const g = color[1];
    const b = color[2];
    return `color(display-p3 ${r} ${g} ${b} / ${alpha})`;
  }

  /**
   * Split bigint unix nanoseconds into seconds and nano seconds.
   * @returns [seconds, nanoSeconds]
   */
  public static splitBigIntTimeToSecondsAndNanoSeconds(
    unixNanos: bigint,
  ): [number, number] {
    const q = unixNanos / 1000_000_000n;
    const r = unixNanos % 1000_000_000n;
    const unixSeconds = r < 0n ? q - 1n : q;
    const nanoSeconds = unixNanos - unixSeconds * 1000_000_000n;
    return [Number(unixSeconds), Number(nanoSeconds)];
  }
}
