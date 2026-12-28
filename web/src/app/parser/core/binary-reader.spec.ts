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

import { BinaryReader } from 'src/app/parser/core/binary-reader';

describe('BinaryReader', () => {
  /**
   * Helper to compress a Uint8Array using gzip
   */
  async function compressData(data: Uint8Array): Promise<Uint8Array> {
    const CompressionStreamAPI = globalThis.CompressionStream;
    if (!CompressionStreamAPI) {
      throw new Error(
        'CompressionStream API is not supported in this environment.',
      );
    }
    const compressionStream = new CompressionStreamAPI('gzip');
    const sourceBlob = new Blob([data as unknown as BlobPart]);
    const compressedStream = sourceBlob.stream().pipeThrough(compressionStream);
    const compressedBuffer = await new Response(compressedStream).arrayBuffer();
    return new Uint8Array(compressedBuffer);
  }

  it('should read the header correctly', () => {
    // Magic: K (75), H (72), I (73), Version: 6
    const buffer = new Uint8Array([75, 72, 73, 6]).buffer;
    const reader = new BinaryReader(buffer);

    const header = reader.readHeader();

    expect(header.magic).toBe('KHI');
    expect(header.version).toBe(6);
    expect(reader.currentOffset).toBe(4);
    expect(reader.hasMore()).toBeFalse();
  });

  it('should throw an error if the buffer is too small for a header', () => {
    const buffer = new Uint8Array([75, 72, 73]).buffer;
    const reader = new BinaryReader(buffer);

    expect(() => reader.readHeader()).toThrowError(
      'Buffer too small to contain header',
    );
  });

  it('should throw an error if readHeader is called when offset is not 0', () => {
    const buffer = new Uint8Array([75, 72, 73, 6]).buffer;
    const reader = new BinaryReader(buffer);

    reader.readHeader(); // First call succeeds

    expect(() => reader.readHeader()).toThrowError(
      'Offset must be 0 to read header',
    );
  });

  it('should read chunks correctly', async () => {
    const data1 = new Uint8Array([10, 20]);
    const compressed1 = await compressData(data1);

    const data2 = new Uint8Array([30, 40, 50]);
    const compressed2 = await compressData(data2);

    // Compute total buffer size
    const bufferSize = 4 + 8 + compressed1.length + 8 + compressed2.length;
    const buffer = new ArrayBuffer(bufferSize);
    const dv = new DataView(buffer);
    const uint8View = new Uint8Array(buffer);

    // Header
    uint8View.set([75, 72, 73, 6], 0);

    // Chunk 1 Header
    dv.setUint32(4, compressed1.length, true);
    dv.setUint32(8, 1, true); // type = 1
    uint8View.set(compressed1, 12);

    // Chunk 2 Header
    const offset2 = 12 + compressed1.length;
    dv.setUint32(offset2, compressed2.length, true);
    dv.setUint32(offset2 + 4, 2, true); // type = 2
    uint8View.set(compressed2, offset2 + 8);

    const reader = new BinaryReader(buffer);
    reader.readHeader();

    expect(reader.hasMore()).toBeTrue();

    const header1 = reader.readChunkHeader();
    const chunk1Data = await reader.readChunkPayload(header1.size);
    expect(header1.size).toBe(compressed1.length);
    expect(header1.typeId).toBe(1);
    expect(Array.from(chunk1Data)).toEqual(Array.from(data1));
    expect(reader.currentOffset).toBe(offset2);

    expect(reader.hasMore()).toBeTrue();

    const header2 = reader.readChunkHeader();
    const chunk2Data = await reader.readChunkPayload(header2.size);
    expect(header2.size).toBe(compressed2.length);
    expect(header2.typeId).toBe(2);
    expect(Array.from(chunk2Data)).toEqual(Array.from(data2));
    expect(reader.currentOffset).toBe(bufferSize);

    expect(reader.hasMore()).toBeFalse();
  });

  it('should read chunk header and payload separately, allowing skipping payload', async () => {
    const data1 = new Uint8Array([10, 20]);
    const compressed1 = await compressData(data1);

    const data2 = new Uint8Array([30, 40, 50]);
    const compressed2 = await compressData(data2);

    const bufferSize = 4 + 8 + compressed1.length + 8 + compressed2.length;
    const buffer = new ArrayBuffer(bufferSize);
    const dv = new DataView(buffer);
    const uint8View = new Uint8Array(buffer);

    // Header
    uint8View.set([75, 72, 73, 6], 0);

    // Chunk 1 Header (type = 99 to be skipped)
    dv.setUint32(4, compressed1.length, true);
    dv.setUint32(8, 99, true);
    uint8View.set(compressed1, 12);

    // Chunk 2 Header (type = 2 to be read)
    const offset2 = 12 + compressed1.length;
    dv.setUint32(offset2, compressed2.length, true);
    dv.setUint32(offset2 + 4, 2, true);
    uint8View.set(compressed2, offset2 + 8);

    const reader = new BinaryReader(buffer);
    reader.readHeader();

    // Read first chunk header
    const header1 = reader.readChunkHeader();
    expect(header1.size).toBe(compressed1.length);
    expect(header1.typeId).toBe(99);
    expect(reader.currentOffset).toBe(12);

    // Skip first chunk payload
    reader.skipChunkPayload(header1.size);
    expect(reader.currentOffset).toBe(offset2);

    // Read second chunk header
    const header2 = reader.readChunkHeader();
    expect(header2.size).toBe(compressed2.length);
    expect(header2.typeId).toBe(2);
    expect(reader.currentOffset).toBe(offset2 + 8);

    // Read payload of second chunk
    const chunk2Data = await reader.readChunkPayload(header2.size);
    expect(Array.from(chunk2Data)).toEqual(Array.from(data2));
    expect(reader.currentOffset).toBe(bufferSize);
    expect(reader.hasMore()).toBeFalse();
  });

  // Rejects an incomplete chunk header when fewer than 8 bytes remain.
  it('should throw an error if chunk header is incomplete', () => {
    // Header (4) + incomplete chunk header (4)
    const buffer = new Uint8Array([75, 72, 73, 6, 2, 0, 0, 0]).buffer;
    const reader = new BinaryReader(buffer);
    reader.readHeader();

    expect(() => reader.readChunkHeader()).toThrowError(
      'Unexpected end of file while reading chunk header',
    );
  });

  // Rejects an incomplete chunk payload when the buffer is truncated before the declared chunk size.
  it('should throw an error if chunk data is incomplete', async () => {
    // Header (4) + chunk header (size=10, type=1) + incomplete data (2)
    const buffer = new Uint8Array([
      75, 72, 73, 6, 10, 0, 0, 0, 1, 0, 0, 0, 255, 255,
    ]).buffer;
    const reader = new BinaryReader(buffer);
    reader.readHeader();
    const header = reader.readChunkHeader();

    await expectAsync(
      reader.readChunkPayload(header.size),
    ).toBeRejectedWithError('Unexpected end of file while reading chunk data');
  });
});
