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

import { HDRColor4, RendererConvertUtil } from './convertutil';

/**
 * Paints one CSS color per pixel on a single-row Display-P3 canvas and returns the stored RGB bytes of every pixel.
 */
function paintOnDisplayP3Canvas(cssColors: readonly string[]): number[] {
  const canvas = document.createElement('canvas');
  canvas.width = cssColors.length;
  canvas.height = 1;
  const ctx = canvas.getContext('2d', { colorSpace: 'display-p3' });
  if (!ctx) {
    throw new Error('Failed to get a 2D context');
  }
  cssColors.forEach((cssColor, x) => {
    ctx.fillStyle = cssColor;
    ctx.fillRect(x, 0, 1, 1);
  });
  const rgba = ctx.getImageData(0, 0, cssColors.length, 1, {
    colorSpace: 'display-p3',
  }).data;
  return Array.from(rgba).filter((_, i) => i % 4 !== 3);
}

/**
 * Returns the RGB channels of a color as the 8-bit values a canvas stores.
 */
function toRGBBytes(color: HDRColor4): number[] {
  return [color[0], color[1], color[2]].map((channel) =>
    Math.round(channel * 255),
  );
}

/**
 * Returns the largest absolute difference between two equally long channel lists.
 */
function maxChannelDifference(
  actual: readonly number[],
  expected: readonly number[],
): number {
  return Math.max(...actual.map((value, i) => Math.abs(value - expected[i])));
}

describe('RendererConvertUtil', () => {
  describe('hexSRGBToHDRColor', () => {
    it('should convert 7-digit hex color to HDRColor4', () => {
      const result = RendererConvertUtil.hexSRGBToHDRColor('#FF0000');
      expect(result).toEqual([1, 0, 0, 1]);
    });

    it('should convert 9-digit hex color to HDRColor4', () => {
      const result = RendererConvertUtil.hexSRGBToHDRColor('#00FF0080');
      expect(result[0]).toBe(0);
      expect(result[1]).toBe(1);
      expect(result[2]).toBe(0);
      expect(result[3]).toBeCloseTo(0.5, 2);
    });
  });

  describe('srgbToDisplayP3', () => {
    // Keeps white and black unchanged because both color spaces share the D65 white point, and passes alpha through.
    it('keeps white and black unchanged and preserves alpha', () => {
      const white = RendererConvertUtil.srgbToDisplayP3(255, 255, 255, 1);
      const black = RendererConvertUtil.srgbToDisplayP3(0, 0, 0, 0.3);

      [1, 1, 1, 1].forEach((value, i) =>
        expect(white[i]).toBeCloseTo(value, 9),
      );
      expect(black).toEqual([0, 0, 0, 0.3]);
    });

    // Converts Material Green 600 to its less saturated Display-P3 encoding.
    it('converts a saturated sRGB color into the Display-P3 gamut', () => {
      const result = RendererConvertUtil.srgbToDisplayP3(67, 160, 71, 0.85);

      expect(result[0]).toBeCloseTo(0.36329, 4);
      expect(result[1]).toBeCloseTo(0.61945, 4);
      expect(result[2]).toBeCloseTo(0.32047, 4);
      expect(result[3]).toBe(0.85);
    });

    // Converts a near-black color whose channels all fall on the linear segment of the sRGB transfer function.
    it('converts dark colors through the linear transfer segment', () => {
      const result = RendererConvertUtil.srgbToDisplayP3(5, 8, 3, 1);

      expect(result[0]).toBeCloseTo(0.0217, 4);
      expect(result[1]).toBeCloseTo(0.03098, 4);
      expect(result[2]).toBeCloseTo(0.01332, 4);
    });

    // Matches what the browser paints for the same CSS sRGB colors on a Display-P3 canvas, within one 8-bit level.
    it('matches the browser conversion of CSS sRGB colors to Display-P3', () => {
      const painted = paintOnDisplayP3Canvas([
        'rgb(67, 160, 71)',
        'rgb(15, 23, 42)',
        'rgb(200, 30, 120)',
      ]);

      const converted = [
        ...toRGBBytes(RendererConvertUtil.srgbToDisplayP3(67, 160, 71, 1)),
        ...toRGBBytes(RendererConvertUtil.srgbToDisplayP3(15, 23, 42, 1)),
        ...toRGBBytes(RendererConvertUtil.srgbToDisplayP3(200, 30, 120, 1)),
      ];

      expect(maxChannelDifference(converted, painted))
        .withContext(`converted=${converted} painted=${painted}`)
        .toBeLessThanOrEqual(1);
    });
  });

  describe('hdrColorToCSSColor', () => {
    it('should convert HDRColor3 to CSS color string', () => {
      const result = RendererConvertUtil.hdrColorToCSSColor([1, 0, 0]);
      expect(result).toBe('color(display-p3 1 0 0 / 1)');
    });

    it('should convert HDRColor4 to CSS color string', () => {
      const result = RendererConvertUtil.hdrColorToCSSColor([0, 1, 0, 0.5]);
      expect(result).toBe('color(display-p3 0 1 0 / 0.5)');
    });
  });

  describe('hdrColorToCSSColorWithAlpha', () => {
    it('should convert HDRColor3 to CSS color string with specified alpha', () => {
      const result = RendererConvertUtil.hdrColorToCSSColorWithAlpha(
        [0, 0, 1],
        0.8,
      );
      expect(result).toBe('color(display-p3 0 0 1 / 0.8)');
    });

    it('should convert HDRColor4 to CSS color string with specified alpha (ignoring original alpha)', () => {
      const result = RendererConvertUtil.hdrColorToCSSColorWithAlpha(
        [0, 0, 1, 0.2],
        0.8,
      );
      expect(result).toBe('color(display-p3 0 0 1 / 0.8)');
    });
  });

  describe('splitBigIntTimeToSecondsAndNanoSeconds', () => {
    it('should split nanoseconds bigint to seconds and nanoseconds', () => {
      const result =
        RendererConvertUtil.splitBigIntTimeToSecondsAndNanoSeconds(1500500000n);
      expect(result[0]).toBe(1);
      expect(result[1]).toBe(500500000);
    });

    it('should handle large values', () => {
      const result =
        RendererConvertUtil.splitBigIntTimeToSecondsAndNanoSeconds(
          1700000000123456789n,
        );
      expect(result[0]).toBe(1700000000);
      expect(result[1]).toBe(123456789);
    });
  });
});
