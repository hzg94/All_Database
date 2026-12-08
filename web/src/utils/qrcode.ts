/**
 * Self-contained ISO/IEC 18004 QR Code encoder (Byte mode, UTF-8, Versions 1–20, EC Level M/L).
 * Generates a boolean matrix (true = dark module, false = light module) with zero external dependencies.
 */

// Error Correction Level M (15% recovery, format indicator bits 0b00)
const ECC_CODEWORDS_PER_BLOCK_M = [
  -1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26,
];
const NUM_ERROR_CORRECTION_BLOCKS_M = [
  -1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16,
];

// Error Correction Level L (7% recovery, format indicator bits 0b01) as high-capacity fallback
const ECC_CODEWORDS_PER_BLOCK_L = [
  -1, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22, 24, 28, 30, 28, 28,
];
const NUM_ERROR_CORRECTION_BLOCKS_L = [
  -1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6, 6, 6, 6, 7, 8,
];

interface EcSpec {
  formatBits: number;
  eccPerBlock: readonly number[];
  numBlocks: readonly number[];
}

const EC_LEVEL_M: EcSpec = {
  formatBits: 0b00,
  eccPerBlock: ECC_CODEWORDS_PER_BLOCK_M,
  numBlocks: NUM_ERROR_CORRECTION_BLOCKS_M,
};

const EC_LEVEL_L: EcSpec = {
  formatBits: 0b01,
  eccPerBlock: ECC_CODEWORDS_PER_BLOCK_L,
  numBlocks: NUM_ERROR_CORRECTION_BLOCKS_L,
};

function getBit(x: number, i: number): boolean {
  return ((x >>> i) & 1) !== 0;
}

function getAlignmentCoordinates(version: number): number[] {
  if (version === 1) return [];
  const numAlign = Math.floor(version / 7) + 2;
  const step = Math.floor((version * 8 + numAlign * 3 + 5) / (numAlign * 4 - 4)) * 2;
  const result = [6];
  for (let pos = version * 4 + 10; result.length < numAlign; pos -= step) {
    result.splice(1, 0, pos);
  }
  return result;
}

function countRawDataModules(version: number): number {
  let result = (16 * version + 128) * version + 64;
  if (version >= 2) {
    const numAlign = Math.floor(version / 7) + 2;
    result -= (25 * numAlign - 10) * numAlign - 55;
    if (version >= 7) {
      result -= 36;
    }
  }
  return result;
}

function getNumDataCodewords(version: number, ec: EcSpec): number {
  return (
    Math.floor(countRawDataModules(version) / 8) -
    ec.eccPerBlock[version] * ec.numBlocks[version]
  );
}

function gfMultiply(x: number, y: number): number {
  let z = 0;
  for (let i = 7; i >= 0; i--) {
    z = (z << 1) ^ ((z >>> 7) * 0x11d);
    z ^= ((y >>> i) & 1) * x;
  }
  return z;
}

function reedSolomonComputeDivisor(degree: number): Uint8Array {
  const result = new Uint8Array(degree);
  result[degree - 1] = 1;
  let root = 1;
  for (let i = 0; i < degree; i++) {
    for (let j = 0; j < degree; j++) {
      result[j] = gfMultiply(result[j], root);
      if (j + 1 < degree) {
        result[j] ^= result[j + 1];
      }
    }
    root = gfMultiply(root, 0x02);
  }
  return result;
}

function reedSolomonComputeRemainder(
  data: Uint8Array,
  divisor: Uint8Array
): Uint8Array {
  const result = new Uint8Array(divisor.length);
  for (let i = 0; i < data.length; i++) {
    const factor = data[i] ^ result[0];
    result.copyWithin(0, 1);
    result[divisor.length - 1] = 0;
    for (let j = 0; j < divisor.length; j++) {
      result[j] ^= gfMultiply(divisor[j], factor);
    }
  }
  return result;
}

function addEccAndInterleave(
  data: Uint8Array,
  version: number,
  ec: EcSpec
): Uint8Array {
  const numBlocks = ec.numBlocks[version];
  const blockEccLen = ec.eccPerBlock[version];
  const rawCodewords = Math.floor(countRawDataModules(version) / 8);
  const numShortBlocks = numBlocks - (rawCodewords % numBlocks);
  const shortBlockLen = Math.floor(rawCodewords / numBlocks);

  const blocks: Uint8Array[] = [];
  const rsDiv = reedSolomonComputeDivisor(blockEccLen);

  for (let i = 0, k = 0; i < numBlocks; i++) {
    const datLen = shortBlockLen - blockEccLen + (i < numShortBlocks ? 0 : 1);
    const dat = data.subarray(k, k + datLen);
    k += datLen;
    const ecc = reedSolomonComputeRemainder(dat, rsDiv);
    const block = new Uint8Array(datLen + blockEccLen);
    block.set(dat, 0);
    block.set(ecc, datLen);
    blocks.push(block);
  }

  const result = new Uint8Array(rawCodewords);
  let outIdx = 0;
  const maxBlockLen = shortBlockLen + 1;
  // Interleave data codewords first, then ECC codewords
  const shortDataLen = shortBlockLen - blockEccLen;
  for (let col = 0; col <= shortDataLen; col++) {
    for (let blk = 0; blk < numBlocks; blk++) {
      if (col === shortDataLen && blk < numShortBlocks) continue;
      result[outIdx++] = blocks[blk][col];
    }
  }
  for (let eccIdx = 0; eccIdx < blockEccLen; eccIdx++) {
    for (let blk = 0; blk < numBlocks; blk++) {
      const dataLen = blk < numShortBlocks ? shortDataLen : maxBlockLen - blockEccLen;
      result[outIdx++] = blocks[blk][dataLen + eccIdx];
    }
  }
  return result;
}

function drawFunctionPatterns(
  version: number,
  modules: boolean[][],
  isFunction: boolean[][]
): void {
  const size = modules.length;

  const setFunctionModule = (row: number, col: number, isDark: boolean) => {
    modules[row][col] = isDark;
    isFunction[row][col] = true;
  };

  // Timing patterns
  for (let i = 0; i < size; i++) {
    setFunctionModule(6, i, i % 2 === 0);
    setFunctionModule(i, 6, i % 2 === 0);
  }

  // Finder patterns + separators
  const drawFinder = (centerRow: number, centerCol: number) => {
    for (let dy = -4; dy <= 4; dy++) {
      for (let dx = -4; dx <= 4; dx++) {
        const r = centerRow + dy;
        const c = centerCol + dx;
        if (r >= 0 && r < size && c >= 0 && c < size) {
          const dist = Math.max(Math.abs(dx), Math.abs(dy));
          setFunctionModule(r, c, dist !== 2 && dist !== 4);
        }
      }
    }
  };
  drawFinder(3, 3);
  drawFinder(3, size - 4);
  drawFinder(size - 4, 3);

  // Alignment patterns
  const alignCoords = getAlignmentCoordinates(version);
  const numAlign = alignCoords.length;
  for (let i = 0; i < numAlign; i++) {
    for (let j = 0; j < numAlign; j++) {
      if (
        (i === 0 && j === 0) ||
        (i === 0 && j === numAlign - 1) ||
        (i === numAlign - 1 && j === 0)
      ) {
        continue;
      }
      const cr = alignCoords[i];
      const cc = alignCoords[j];
      for (let dy = -2; dy <= 2; dy++) {
        for (let dx = -2; dx <= 2; dx++) {
          setFunctionModule(
            cr + dy,
            cc + dx,
            Math.max(Math.abs(dx), Math.abs(dy)) !== 1
          );
        }
      }
    }
  }

  // Reserve format info slots (dummy false, overwritten later per mask)
  for (let i = 0; i <= 8; i++) {
    if (i !== 6) {
      setFunctionModule(8, i, false);
      setFunctionModule(i, 8, false);
    }
  }
  for (let i = 0; i < 8; i++) {
    setFunctionModule(8, size - 1 - i, false);
  }
  for (let i = 0; i < 7; i++) {
    setFunctionModule(size - 1 - i, 8, false);
  }
  // Dark module
  setFunctionModule(size - 8, 8, true);

  // Version info (Version >= 7)
  if (version >= 7) {
    let rem = version;
    for (let i = 0; i < 12; i++) {
      rem = (rem << 1) ^ ((rem >>> 11) * 0x1f25);
    }
    const bits = (version << 12) | rem;
    for (let i = 0; i < 18; i++) {
      const bit = getBit(bits, i);
      const a = Math.floor(i / 3);
      const b = (i % 3) + size - 11;
      setFunctionModule(b, a, bit);
      setFunctionModule(a, b, bit);
    }
  }
}

function drawFormatBits(
  ec: EcSpec,
  mask: number,
  modules: boolean[][],
  isFunction: boolean[][]
): void {
  const size = modules.length;
  const data = (ec.formatBits << 3) | mask;
  let rem = data;
  for (let i = 0; i < 10; i++) {
    rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
  }
  const bits = ((data << 10) | rem) ^ 0x5412;

  const setFmt = (row: number, col: number, bit: boolean) => {
    modules[row][col] = bit;
    isFunction[row][col] = true;
  };

  // First copy (around top-left finder)
  for (let i = 0; i <= 5; i++) setFmt(i, 8, getBit(bits, i));
  setFmt(7, 8, getBit(bits, 6));
  setFmt(8, 8, getBit(bits, 7));
  setFmt(8, 7, getBit(bits, 8));
  for (let i = 9; i < 15; i++) setFmt(8, 14 - i, getBit(bits, i));

  // Second copy (top-right + bottom-left)
  for (let i = 0; i < 8; i++) setFmt(8, size - 1 - i, getBit(bits, i));
  for (let i = 8; i < 15; i++) setFmt(size - 15 + i, 8, getBit(bits, i));
  setFmt(size - 8, 8, true);
}

function drawCodewords(
  data: Uint8Array,
  modules: boolean[][],
  isFunction: boolean[][]
): void {
  const size = modules.length;
  let bitIdx = 0;
  const totalBits = data.length * 8;
  let upward = true;

  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let vert = 0; vert < size; vert++) {
      const row = upward ? size - 1 - vert : vert;
      for (let j = 0; j < 2; j++) {
        const col = right - j;
        if (!isFunction[row][col]) {
          let dark = false;
          if (bitIdx < totalBits) {
            dark = getBit(data[bitIdx >>> 3], 7 - (bitIdx & 7));
            bitIdx++;
          }
          modules[row][col] = dark;
        }
      }
    }
    upward = !upward;
  }
}

function applyMask(
  mask: number,
  modules: boolean[][],
  isFunction: boolean[][]
): void {
  const size = modules.length;
  for (let r = 0; r < size; r++) {
    for (let c = 0; c < size; c++) {
      if (isFunction[r][c]) continue;
      let invert = false;
      switch (mask) {
        case 0:
          invert = (r + c) % 2 === 0;
          break;
        case 1:
          invert = r % 2 === 0;
          break;
        case 2:
          invert = c % 3 === 0;
          break;
        case 3:
          invert = (r + c) % 3 === 0;
          break;
        case 4:
          invert = (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
          break;
        case 5:
          invert = ((r * c) % 2) + ((r * c) % 3) === 0;
          break;
        case 6:
          invert = (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
          break;
        case 7:
          invert = (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
          break;
      }
      if (invert) {
        modules[r][c] = !modules[r][c];
      }
    }
  }
}

function computePenaltyScore(modules: boolean[][]): number {
  const size = modules.length;
  let penalty = 0;

  const scoreLine = (line: boolean[]) => {
    // Rule N1: 5+ consecutive same-color modules
    let runColor = line[0];
    let runLen = 1;
    for (let i = 1; i < size; i++) {
      if (line[i] === runColor) {
        runLen++;
        if (runLen === 5) penalty += 3;
        else if (runLen > 5) penalty += 1;
      } else {
        runColor = line[i];
        runLen = 1;
      }
    }

    // Rule N3: Finder-like 1:1:3:1:1 pattern bordered by 4 light modules
    for (let i = 0; i <= size - 7; i++) {
      if (
        line[i] &&
        !line[i + 1] &&
        line[i + 2] &&
        line[i + 3] &&
        line[i + 4] &&
        !line[i + 5] &&
        line[i + 6]
      ) {
        const leftLight =
          i >= 4 && !line[i - 1] && !line[i - 2] && !line[i - 3] && !line[i - 4];
        const rightLight =
          i + 10 < size &&
          !line[i + 7] &&
          !line[i + 8] &&
          !line[i + 9] &&
          !line[i + 10];
        if (leftLight || rightLight) {
          penalty += 40;
        }
      }
    }
  };

  for (let r = 0; r < size; r++) {
    scoreLine(modules[r]);
  }
  for (let c = 0; c < size; c++) {
    const colLine: boolean[] = new Array(size);
    for (let r = 0; r < size; r++) colLine[r] = modules[r][c];
    scoreLine(colLine);
  }

  // Rule N2: 2x2 blocks of identical color
  for (let r = 0; r < size - 1; r++) {
    for (let c = 0; c < size - 1; c++) {
      const color = modules[r][c];
      if (
        color === modules[r][c + 1] &&
        color === modules[r + 1][c] &&
        color === modules[r + 1][c + 1]
      ) {
        penalty += 3;
      }
    }
  }

  // Rule N4: Balance of dark and light modules
  let darkCount = 0;
  for (let r = 0; r < size; r++) {
    for (let c = 0; c < size; c++) {
      if (modules[r][c]) darkCount++;
    }
  }
  const total = size * size;
  const k = Math.ceil(Math.abs(darkCount * 20 - total * 10) / total) - 1;
  if (k > 0) penalty += k * 10;

  return penalty;
}

export function encodeQrMatrix(text: string): boolean[][] {
  const bytes = new TextEncoder().encode(text);

  let selectedEc: EcSpec = EC_LEVEL_M;
  let selectedVersion = -1;

  for (const ec of [EC_LEVEL_M, EC_LEVEL_L]) {
    for (let v = 1; v <= 20; v++) {
      const countBits = v <= 9 ? 8 : 16;
      const neededBits = 4 + countBits + bytes.length * 8;
      const capBits = getNumDataCodewords(v, ec) * 8;
      if (neededBits <= capBits) {
        selectedEc = ec;
        selectedVersion = v;
        break;
      }
    }
    if (selectedVersion !== -1) break;
  }

  if (selectedVersion === -1) {
    throw new Error('二维码内容超出最大容量限制');
  }

  const dataCapCodewords = getNumDataCodewords(selectedVersion, selectedEc);
  const dataCapBits = dataCapCodewords * 8;
  const bits: number[] = [];

  const appendBits = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) {
      bits.push((val >>> i) & 1);
    }
  };

  // Byte mode indicator (0100) + character count
  appendBits(0b0100, 4);
  appendBits(bytes.length, selectedVersion <= 9 ? 8 : 16);
  for (const b of bytes) {
    appendBits(b, 8);
  }

  // Terminator (up to 4 zeros)
  appendBits(0, Math.min(4, dataCapBits - bits.length));
  // Pad to byte boundary
  appendBits(0, (8 - (bits.length % 8)) % 8);
  // Pad alternating 0xEC / 0x11 codewords
  for (let padByte = 0xec; bits.length < dataCapBits; padByte ^= 0xec ^ 0x11) {
    appendBits(padByte, 8);
  }

  const dataCodewords = new Uint8Array(dataCapCodewords);
  for (let i = 0; i < bits.length; i++) {
    dataCodewords[i >>> 3] |= bits[i] << (7 - (i & 7));
  }

  const allCodewords = addEccAndInterleave(
    dataCodewords,
    selectedVersion,
    selectedEc
  );

  const size = selectedVersion * 4 + 17;
  const modules: boolean[][] = Array.from({ length: size }, () =>
    new Array<boolean>(size).fill(false)
  );
  const isFunction: boolean[][] = Array.from({ length: size }, () =>
    new Array<boolean>(size).fill(false)
  );

  drawFunctionPatterns(selectedVersion, modules, isFunction);
  drawCodewords(allCodewords, modules, isFunction);

  let bestMask = 0;
  let minPenalty = Infinity;
  for (let mask = 0; mask < 8; mask++) {
    applyMask(mask, modules, isFunction);
    drawFormatBits(selectedEc, mask, modules, isFunction);
    const penalty = computePenaltyScore(modules);
    if (penalty < minPenalty) {
      minPenalty = penalty;
      bestMask = mask;
    }
    applyMask(mask, modules, isFunction); // revert mask
  }

  applyMask(bestMask, modules, isFunction);
  drawFormatBits(selectedEc, bestMask, modules, isFunction);

  return modules;
}
