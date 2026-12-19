// Windows 向けのアイコン（src/autolog/cmd/autolog/assets/autolog.ico）を作る。
//
// Android のアイコン（res/drawable/ic_launcher_foreground.xml）と同じ時計の形を、
// 同じ背景色の角丸の四角に載せる。exe のアイコン（rsrc で .syso にして埋める）と
// タスクトレイのアイコン（go:embed）の両方に使う。
//
// 使い方: node src/tools/make_windows_icon.mjs
// 形を変えたときだけ動かし、出来た .ico をコミットする（ビルドのたびには作らない）。

import fs from 'node:fs'
import path from 'node:path'
import zlib from 'node:zlib'
import { fileURLToPath } from 'node:url'

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const OUT = path.join(ROOT, 'src', 'autolog', 'cmd', 'autolog', 'assets', 'autolog.ico')

// 小さい大きさは DIB（どの Windows でも読める）、256 は PNG で入れる。
const DIB_SIZES = [16, 20, 24, 32, 40, 48, 64]
const PNG_SIZES = [256]

const BACKGROUND = [0x1e, 0x3a, 0x5f]
const FOREGROUND = [0xff, 0xff, 0xff]

// 形はアイコンの一辺を 1 とした座標で書く。Android の 108dp の図の時計（外径 24・内径 18・針の幅 3）を、
// 外径が 0.40 になるよう拡げた。
const R_OUT = 0.40
const unit = R_OUT / 24
const R_IN = 18 * unit
const HAND_HALF = 1.5 * unit
const CENTER = [0.5, 0.5]
const HOUR_TIP = [0.5, 0.5 - 14 * unit]
const MINUTE_TIP = [0.5 + 10 * unit, 0.5 + 6 * unit]
const CORNER = 0.18

function capsuleDistance(p, a, b) {
  const pa = [p[0] - a[0], p[1] - a[1]]
  const ba = [b[0] - a[0], b[1] - a[1]]
  const h = Math.max(0, Math.min(1, (pa[0] * ba[0] + pa[1] * ba[1]) / (ba[0] * ba[0] + ba[1] * ba[1])))
  return Math.hypot(pa[0] - ba[0] * h, pa[1] - ba[1] * h)
}

function insideRoundedSquare(p) {
  const q = [Math.abs(p[0] - 0.5) - (0.5 - CORNER), Math.abs(p[1] - 0.5) - (0.5 - CORNER)]
  const outside = Math.hypot(Math.max(q[0], 0), Math.max(q[1], 0)) + Math.min(Math.max(q[0], q[1]), 0)
  return outside <= CORNER
}

function isClock(p) {
  const r = Math.hypot(p[0] - CENTER[0], p[1] - CENTER[1])
  if (r <= R_OUT && r >= R_IN) return true
  return capsuleDistance(p, CENTER, HOUR_TIP) <= HAND_HALF || capsuleDistance(p, CENTER, MINUTE_TIP) <= HAND_HALF
}

// render は size×size の RGBA を返す（4×4 のスーパーサンプリングでふちを滑らかにする）。
function render(size) {
  const SS = 4
  const rgba = Buffer.alloc(size * size * 4)
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      let bg = 0
      let fg = 0
      for (let sy = 0; sy < SS; sy++) {
        for (let sx = 0; sx < SS; sx++) {
          const p = [(x + (sx + 0.5) / SS) / size, (y + (sy + 0.5) / SS) / size]
          if (!insideRoundedSquare(p)) continue
          if (isClock(p)) fg++
          else bg++
        }
      }
      const total = SS * SS
      const alpha = (bg + fg) / total
      const i = (y * size + x) * 4
      if (alpha === 0) continue
      for (let c = 0; c < 3; c++) {
        rgba[i + c] = Math.round((BACKGROUND[c] * bg + FOREGROUND[c] * fg) / (bg + fg))
      }
      rgba[i + 3] = Math.round(alpha * 255)
    }
  }
  return rgba
}

function dib(size, rgba) {
  const header = Buffer.alloc(40)
  header.writeUInt32LE(40, 0)
  header.writeInt32LE(size, 4)
  header.writeInt32LE(size * 2, 8) // XOR と AND を合わせた高さ
  header.writeUInt16LE(1, 12)
  header.writeUInt16LE(32, 14)
  const pixels = Buffer.alloc(size * size * 4)
  for (let y = 0; y < size; y++) {
    const src = (size - 1 - y) * size * 4 // 下から上へ
    for (let x = 0; x < size; x++) {
      const s = src + x * 4
      const d = (y * size + x) * 4
      pixels[d] = rgba[s + 2]
      pixels[d + 1] = rgba[s + 1]
      pixels[d + 2] = rgba[s]
      pixels[d + 3] = rgba[s + 3]
    }
  }
  const maskStride = Math.ceil(size / 32) * 4
  const mask = Buffer.alloc(maskStride * size) // 全部 0（アルファで抜く）
  return Buffer.concat([header, pixels, mask])
}

const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
  let c = n
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
  return c >>> 0
})

function crc32(buf) {
  let c = 0xffffffff
  for (const b of buf) c = CRC_TABLE[(c ^ b) & 0xff] ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

function chunk(type, data) {
  const length = Buffer.alloc(4)
  length.writeUInt32BE(data.length)
  const body = Buffer.concat([Buffer.from(type, 'ascii'), data])
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(body))
  return Buffer.concat([length, body, crc])
}

function png(size, rgba) {
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(size, 0)
  ihdr.writeUInt32BE(size, 4)
  ihdr[8] = 8 // ビット深度
  ihdr[9] = 6 // RGBA
  const raw = Buffer.alloc(size * (size * 4 + 1))
  for (let y = 0; y < size; y++) {
    raw[y * (size * 4 + 1)] = 0
    rgba.copy(raw, y * (size * 4 + 1) + 1, y * size * 4, (y + 1) * size * 4)
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', zlib.deflateSync(raw, { level: 9 })),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

const images = [
  ...DIB_SIZES.map((size) => ({ size, data: dib(size, render(size)) })),
  ...PNG_SIZES.map((size) => ({ size, data: png(size, render(size)) })),
]

const dir = Buffer.alloc(6)
dir.writeUInt16LE(0, 0)
dir.writeUInt16LE(1, 2)
dir.writeUInt16LE(images.length, 4)
let offset = 6 + images.length * 16
const entries = images.map(({ size, data }) => {
  const e = Buffer.alloc(16)
  e[0] = size >= 256 ? 0 : size
  e[1] = size >= 256 ? 0 : size
  e.writeUInt16LE(1, 4)
  e.writeUInt16LE(32, 6)
  e.writeUInt32LE(data.length, 8)
  e.writeUInt32LE(offset, 12)
  offset += data.length
  return e
})

fs.mkdirSync(path.dirname(OUT), { recursive: true })
fs.writeFileSync(OUT, Buffer.concat([dir, ...entries, ...images.map((i) => i.data)]))
console.log(`wrote ${path.relative(ROOT, OUT)} (${images.map((i) => i.size).join(', ')})`)
