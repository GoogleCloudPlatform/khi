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

import {
  BufferLayoutBuilder,
  nextCapacity,
} from 'src/app/store/domain/buffer-util';

describe('buffer-util', () => {
  describe('nextCapacity', () => {
    it('returns initialCapacity when currentCapacity is zero and minCapacity is small', () => {
      expect(nextCapacity(0, 10, 1024)).toBe(1024);
    });

    it('uses default initialCapacity of 1024 when omitted', () => {
      expect(nextCapacity(0, 10)).toBe(1024);
    });

    it('handles negative currentCapacity by treating it as zero', () => {
      expect(nextCapacity(-1, 10)).toBe(1024);
    });

    it('returns minCapacity when currentCapacity is zero and minCapacity exceeds initialCapacity', () => {
      expect(nextCapacity(0, 2048, 1024)).toBe(2048);
    });

    it('doubles current capacity when double exceeds minCapacity', () => {
      expect(nextCapacity(1024, 1500)).toBe(2048);
    });

    it('doubles capacity even when minCapacity is less than or equal to currentCapacity', () => {
      expect(nextCapacity(1024, 1024)).toBe(2048);
      expect(nextCapacity(1024, 500)).toBe(2048);
    });

    it('doubles repeatedly until capacity satisfies minCapacity', () => {
      expect(nextCapacity(1024, 5000)).toBe(8192);
    });
  });

  describe('BufferLayoutBuilder', () => {
    it('calculates sequential field offsets with default 4-byte alignment', () => {
      const builder = new BufferLayoutBuilder();
      const offset1 = builder.addField(10, 4);
      const offset2 = builder.addField(10, 4);

      expect(offset1).toBe(0);
      expect(offset2).toBe(40);
      expect(builder.totalBytes).toBe(80);
    });

    it('aligns offsets to specified alignment boundaries', () => {
      const builder = new BufferLayoutBuilder();
      // 5 items of 2 bytes = 10 bytes (offset 0..10)
      const offset16 = builder.addField(5, 2, 2);
      expect(offset16).toBe(0);
      // Next field requires 8-byte alignment, 10 aligned to 8 is 16
      const offset64 = builder.addField(2, 8, 8);
      expect(offset64).toBe(16);
      expect(builder.totalBytes).toBe(32);
    });

    it('handles capacity of 0 correctly', () => {
      const builder = new BufferLayoutBuilder();
      const offset1 = builder.addField(0, 4);
      const offset2 = builder.addField(0, 8, 8);

      expect(offset1).toBe(0);
      expect(offset2).toBe(0);
      expect(builder.totalBytes).toBe(0);
    });
  });
});
