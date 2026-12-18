/**
 * Minimal self-contained QR Code encoder (ISO/IEC 18004, Byte mode, ECC-L, versions 1-14).
 * Zero external dependencies; outputs a boolean matrix for crisp inline SVG rendering.
 */

// GF(256) log/antilog tables with primitive polynomial 0x11d
const EXP = new Uint8Array(512);
const LOG = new Uint8Array(256);
{
  let x = 1;
  for (let i = 0; i < 255; i++) {
    EXP[i] = x;
    LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) {
    EXP[i] = EXP[i - 255];
  }
}

function gfMul(a: number, b: number): number {
  if (a === 0 || b === 0) return 0;
  return EXP[LOG[a] + LOG[b]];
}

const SHARED_TEXT_ENCODER = new TextEncoder();
const RS_POLY_CACHE = new Map<number, Uint8Array>();

function rsGeneratorPoly(degree: number): Uint8Array {
  const cached = RS_POLY_CACHE.get(degree);
  if (cached) return cached;
  let poly = new Uint8Array([1]);
  for (let i = 0; i < degree; i++) {
    const next = new Uint8Array(poly.length + 1);
    const factor = EXP[i];
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j];
      next[j + 1] ^= gfMul(poly[j], factor);
    }
    poly = next;
  }
  RS_POLY_CACHE.set(degree, poly);
  return poly;
}

function rsEncode(data: Uint8Array, ecCount: number): Uint8Array {
  const gen = rsGeneratorPoly(ecCount);
  const rem = new Uint8Array(ecCount);
  const last = ecCount - 1;
  for (let i = 0; i < data.length; i++) {
    const factor = data[i] ^ rem[0];
    if (factor !== 0) {
      const logF = LOG[factor];
      for (let j = 0; j < last; j++) {
        const g = gen[j + 1];
        rem[j] = rem[j + 1] ^ (g !== 0 ? EXP[LOG[g] + logF] : 0);
      }
      const gLast = gen[ecCount];
      rem[last] = gLast !== 0 ? EXP[LOG[gLast] + logF] : 0;
    } else {
      for (let j = 0; j < last; j++) {
        rem[j] = rem[j + 1];
      }
      rem[last] = 0;
    }
  }
  return rem;
}

interface VersionSpec {
  version: number;
  totalCodewords: number;
  dataCapacity: number;
  ecPerBlock: number;
  blocks: [number, number][]; // [count, dataCodewords]
  align: number[];
}

// ECC Level L specifications for versions 1..14 (supports up to 458 UTF-8 bytes)
const VERSIONS: VersionSpec[] = [
  { version: 1, totalCodewords: 26, dataCapacity: 19, ecPerBlock: 7, blocks: [[1, 19]], align: [] },
  { version: 2, totalCodewords: 44, dataCapacity: 34, ecPerBlock: 10, blocks: [[1, 34]], align: [6, 18] },
  { version: 3, totalCodewords: 70, dataCapacity: 55, ecPerBlock: 15, blocks: [[1, 55]], align: [6, 22] },
  { version: 4, totalCodewords: 100, dataCapacity: 80, ecPerBlock: 20, blocks: [[1, 80]], align: [6, 26] },
  { version: 5, totalCodewords: 134, dataCapacity: 108, ecPerBlock: 26, blocks: [[1, 108]], align: [6, 30] },
  { version: 6, totalCodewords: 172, dataCapacity: 136, ecPerBlock: 18, blocks: [[2, 68]], align: [6, 34] },
  { version: 7, totalCodewords: 196, dataCapacity: 156, ecPerBlock: 20, blocks: [[2, 78]], align: [6, 22, 38] },
  { version: 8, totalCodewords: 242, dataCapacity: 194, ecPerBlock: 24, blocks: [[2, 97]], align: [6, 24, 42] },
  { version: 9, totalCodewords: 292, dataCapacity: 232, ecPerBlock: 30, blocks: [[2, 116]], align: [6, 26, 46] },
  { version: 10, totalCodewords: 346, dataCapacity: 274, ecPerBlock: 18, blocks: [[2, 68], [2, 69]], align: [6, 28, 50] },
  { version: 11, totalCodewords: 404, dataCapacity: 324, ecPerBlock: 20, blocks: [[4, 81]], align: [6, 30, 54] },
  { version: 12, totalCodewords: 466, dataCapacity: 370, ecPerBlock: 24, blocks: [[2, 92], [2, 93]], align: [6, 32, 58] },
  { version: 13, totalCodewords: 532, dataCapacity: 428, ecPerBlock: 26, blocks: [[4, 107]], align: [6, 34, 62] },
  { version: 14, totalCodewords: 581, dataCapacity: 461, ecPerBlock: 30, blocks: [[3, 115], [1, 116]], align: [6, 26, 46, 66] },
];

// Format info bits for ECC-L (01) and mask 0..7, precomputed with BCH(15,5) + 0x5412 mask
const FORMAT_INFO_L = [0x77c4, 0x72f3, 0x7daa, 0x789d, 0x662f, 0x6318, 0x6c41, 0x6976];

function versionInfoBits(version: number): number {
  let d = version << 12;
  const g = 0x1f25;
  for (let i = 17; i >= 12; i--) {
    if ((d >>> i) & 1) d ^= g << (i - 12);
  }
  return (version << 12) | d;
}

export function encodeQrMatrix(text: string): boolean[][] {
  const bytes = SHARED_TEXT_ENCODER.encode(text);
  const byteLen = bytes.length;
  let spec: VersionSpec | undefined;
  let dataCapacity = 0;

  for (let i = 0; i < VERSIONS.length; i++) {
    const v = VERSIONS[i];
    const headerBits = v.version <= 9 ? 12 : 20;
    if (headerBits + byteLen * 8 <= v.dataCapacity * 8) {
      spec = v;
      dataCapacity = v.dataCapacity;
      break;
    }
  }
  if (!spec) {
    throw new Error('QR payload exceeds supported length');
  }

  // Pack Byte mode (0100), char count, data, 4-bit terminator, and pad bytes directly into Uint8Array.
  const dataBytes = new Uint8Array(dataCapacity);
  let byteIdx = 0;
  let carryLo = 0;
  if (spec.version <= 9) {
    dataBytes[byteIdx++] = 0x40 | (byteLen >>> 4);
    carryLo = byteLen & 0x0f;
  } else {
    dataBytes[byteIdx++] = 0x40 | (byteLen >>> 12);
    dataBytes[byteIdx++] = (byteLen >>> 4) & 0xff;
    carryLo = byteLen & 0x0f;
  }
  for (let i = 0; i < byteLen; i++) {
    const b = bytes[i];
    dataBytes[byteIdx++] = (carryLo << 4) | (b >>> 4);
    carryLo = b & 0x0f;
  }
  if (byteIdx < dataCapacity) {
    dataBytes[byteIdx++] = carryLo << 4; // low 4 bits are the 0000 terminator
  }
  let padToggle = 0;
  while (byteIdx < dataCapacity) {
    dataBytes[byteIdx++] = padToggle === 0 ? 0xec : 0x11;
    padToggle ^= 1;
  }

  // Split into RS blocks & interleave into a pre-sized Uint8Array
  const dataBlocks: Uint8Array[] = [];
  const ecBlocks: Uint8Array[] = [];
  let offset = 0;
  let maxDataLen = 0;
  for (let bi = 0; bi < spec.blocks.length; bi++) {
    const [count, len] = spec.blocks[bi];
    if (len > maxDataLen) maxDataLen = len;
    for (let i = 0; i < count; i++) {
      const slice = dataBytes.subarray(offset, offset + len);
      offset += len;
      dataBlocks.push(slice);
      ecBlocks.push(rsEncode(slice, spec.ecPerBlock));
    }
  }

  const finalBytes = new Uint8Array(spec.totalCodewords);
  let finalIdx = 0;
  const numBlocks = dataBlocks.length;
  for (let i = 0; i < maxDataLen; i++) {
    for (let b = 0; b < numBlocks; b++) {
      const blk = dataBlocks[b];
      if (i < blk.length) finalBytes[finalIdx++] = blk[i];
    }
  }
  for (let i = 0; i < spec.ecPerBlock; i++) {
    for (let b = 0; b < numBlocks; b++) {
      finalBytes[finalIdx++] = ecBlocks[b][i];
    }
  }

  const size = spec.version * 4 + 17;
  const modules: boolean[][] = Array.from({ length: size }, () => Array(size).fill(false));
  const isFunc = new Uint8Array(size * size);

  const setFunc = (r: number, c: number, val: boolean) => {
    if (r < 0 || r >= size || c < 0 || c >= size) return;
    modules[r][c] = val;
    isFunc[r * size + c] = 1;
  };

  // Finder patterns + separators
  const drawFinder = (r0: number, c0: number) => {
    for (let dr = -1; dr <= 7; dr++) {
      for (let dc = -1; dc <= 7; dc++) {
        const r = r0 + dr;
        const c = c0 + dc;
        if (r < 0 || r >= size || c < 0 || c >= size) continue;
        const inOuter = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
        const border = dr === 0 || dr === 6 || dc === 0 || dc === 6;
        const center = dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4;
        setFunc(r, c, inOuter && (border || center));
      }
    }
  };
  drawFinder(0, 0);
  drawFinder(0, size - 7);
  drawFinder(size - 7, 0);

  // Timing patterns
  for (let i = 8; i < size - 8; i++) {
    setFunc(6, i, i % 2 === 0);
    setFunc(i, 6, i % 2 === 0);
  }

  // Alignment patterns
  const align = spec.align;
  for (const r of align) {
    for (const c of align) {
      if (isFunc[r * size + c]) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const dark = Math.max(Math.abs(dr), Math.abs(dc)) !== 1;
          setFunc(r + dr, c + dc, dark);
        }
      }
    }
  }

  // Dark module
  setFunc(size - 8, 8, true);

  // Reserve format info areas
  for (let i = 0; i <= 8; i++) {
    if (i !== 6) {
      isFunc[8 * size + i] = 1;
      isFunc[i * size + 8] = 1;
    }
  }
  for (let i = 0; i < 8; i++) {
    isFunc[8 * size + (size - 1 - i)] = 1;
    isFunc[(size - 1 - i) * size + 8] = 1;
  }

  // Version info (versions >= 7)
  if (spec.version >= 7) {
    const vBits = versionInfoBits(spec.version);
    for (let i = 0; i < 18; i++) {
      const bit = Boolean((vBits >>> i) & 1);
      const a = Math.floor(i / 3);
      const b = (i % 3) + size - 11;
      setFunc(a, b, bit);
      setFunc(b, a, bit);
    }
  }

  // Place data bits (zigzag) + mask 0 ((r + c) % 2 === 0)
  const maskId = 0;
  let bitIndex = 0;
  const totalBits = finalIdx * 8;
  let upward = true;

  for (let col = size - 1; col >= 1; col -= 2) {
    if (col === 6) col--;
    for (let step = 0; step < size; step++) {
      const row = upward ? size - 1 - step : step;
      const rowOffset = row * size;
      const rowMod = modules[row];
      for (let dx = 0; dx < 2; dx++) {
        const c = col - dx;
        if (isFunc[rowOffset + c]) continue;
        let bit = false;
        if (bitIndex < totalBits) {
          bit = ((finalBytes[bitIndex >>> 3] >>> (7 - (bitIndex & 7))) & 1) !== 0;
          bitIndex++;
        }
        if (((row + c) & 1) === 0) bit = !bit;
        rowMod[c] = bit;
      }
    }
    upward = !upward;
  }

  // Write format info for ECC-L, mask 0
  const fmt = FORMAT_INFO_L[maskId];
  for (let i = 0; i < 15; i++) {
    const bit = Boolean((fmt >>> i) & 1);
    if (i < 6) modules[i][8] = bit;
    else if (i < 8) modules[i + 1][8] = bit;
    else modules[size - 15 + i][8] = bit;

    if (i < 8) modules[8][size - 1 - i] = bit;
    else if (i < 9) modules[8][15 - i] = bit;
    else modules[8][14 - i] = bit;
  }

  return modules;
}
