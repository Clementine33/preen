// The detail page's pure derivations: everything computed from the work, its content
// manifest (docs/api.md "Work content manifest") and raw text, independent of
// any component — which makes them the unit-test focus.

import type { WorkContent, WorkContentCopy, WorkContentDir, WorkContentFile, WorkDetail, WorkFileKind, WorkListening } from '@/lib/api/types'
import type { QueueItem } from '@/stores/player'

/** Older refreshes fetched Japanese titles for originals, including subtitled ones. */
export function titleLang(work: WorkDetail | null): string {
  const slot = work?.edition_tree.find(s => s.root.rj === work.rj)
  const fallback = work?.relation.role === 'original'
    ? 'JPN'
    : work?.language
  const language = work?.title_language ?? slot?.language ?? work?.relation.language ?? fallback
  if (language === 'CHI_HANS')
    return 'zh-Hans'
  if (language === 'CHI_HANT')
    return 'zh-Hant'
  return 'ja'
}

/* ── Tree walking ── */

function* walkFiles(dir: WorkContentDir, naturalOrder = false): Generator<WorkContentFile> {
  const children = naturalOrder
    ? [...dir.children].sort((a, b) =>
        Number('children' in a) - Number('children' in b) || a.name.localeCompare(b.name, undefined, { numeric: true }),
      )
    : dir.children
  for (const child of children) {
    if ('children' in child)
      yield* walkFiles(child, naturalOrder)
    else yield child
  }
}

/** The directory a breadcrumb of names points at, or null when the path is gone. */
export function dirAt(tree: WorkContentDir, cwd: readonly string[]): WorkContentDir | null {
  let node: WorkContentDir = tree
  for (const segment of cwd) {
    const next = node.children.find((child): child is WorkContentDir => 'children' in child && child.name === segment)
    if (!next)
      return null
    node = next
  }
  return node
}

/** Recursive per-kind counts of a directory (lrc counts as txt). */
export function dirCounts(dir: WorkContentDir): { aud: number, img: number, txt: number, vid: number } {
  const counts = { aud: 0, img: 0, txt: 0, vid: 0 }
  for (const child of walkFiles(dir)) {
    if (child.kind === 'aud')
      counts.aud++
    else if (child.kind === 'img')
      counts.img++
    else if (child.kind === 'vid')
      counts.vid++
    else if (child.kind === 'txt' || child.kind === 'lrc')
      counts.txt++
  }
  return counts
}

/** Total files of every kind under a directory. */
export function fileCount(dir: WorkContentDir): number {
  let n = 0
  for (const _ of walkFiles(dir)) n++
  return n
}

/** First readable `.txt` script path under a directory (direct children first). */
export function firstTextFile(dir: WorkContentDir | null): string | null {
  if (!dir)
    return null
  for (const child of dir.children) {
    if (!('children' in child) && child.kind === 'txt')
      return child.rel_path
  }
  for (const child of dir.children) {
    if ('children' in child) {
      const nested = firstTextFile(child)
      if (nested !== null)
        return nested
    }
  }
  return null
}

/* ── Image sets ── */

export interface ImageSet {
  id: string
  /** The set's path from the copy root; the label chip shows the id, the title the path. */
  path: string
  /** Depth from the copy root; the cover set is the shallowest (表紙 convention). */
  depth: number
  files: WorkContentFile[]
  cover: boolean
}

/**
 * An image set is every directory that directly holds images (v3). The cover
 * set is the shallowest one — ties resolved by tree order, the order a real
 * work's folders sit in — and sorts first; the rest keep walk order.
 */
export function imageSets(tree: WorkContentDir): ImageSet[] {
  const found: ImageSet[] = []
  const walk = (dir: WorkContentDir, depth: number, path: string): void => {
    const imgs = dir.children.filter((child): child is WorkContentFile => !('children' in child) && child.kind === 'img')
    if (imgs.length > 0) {
      found.push({
        id: dir.name,
        path,
        depth,
        files: imgs,
        cover: false,
      })
    }
    for (const child of dir.children) {
      if ('children' in child) {
        walk(child, depth + 1, path
          ? `${path}/${child.name}`
          : child.name)
      }
    }
  }
  walk(tree, 0, '')
  const minDepth = Math.min(...found.map(set => set.depth))
  const cover = found.find(set => set.depth === minDepth)
  if (cover)
    cover.cover = true
  return cover
    ? [
        cover,
        ...found.filter(set => set !== cover),
      ]
    : found
}

/** An image taller than 2.5× its width reads as a scroll: fit-width, pan vertically (v3). */
export function isScrollShape(width: number | null, height: number | null): boolean {
  return width !== null && height !== null && height > 0 && width / height < 1 / 2.5
}

/* ── Tracks ── */

export interface Track {
  /** Unique identity: variant + stem, so same-named files in sibling variants stay apart. */
  key: string
  /** The extension-stripped basename every format of this track shares. */
  stem: string
  /** The folder path with format markers removed ("SE有"); '' when the tracks sit at the root. */
  variant: string
  /** The file per format; tracks remain listed when the browsed format is missing. */
  files: Partial<Record<string, WorkContentFile>>
  /** Every format this track exists in, in first-seen order. */
  formats: string[]
  /** Automatic timed lyrics: stem/full filename first, then another audio format's filename. */
  lrcRel: string | null
  duration: number | null
}

const stemOf = (name: string): string => name.replace(/\.[^.]+$/, '')
const dirOf = (relPath: string): string => relPath.slice(0, Math.max(relPath.lastIndexOf('/'), 0))

/**
 * A folder path with the work's own format markers removed from every segment
 * ("wav_se_on" and "mp3_se_on" both become "se_on"), so the same variant of
 * different formats meets while sibling variants stay apart.
 */
// ponytail: keyword heuristic; add to the noise list when a real work misses.
function variantOf(dir: string, formats: readonly string[]): string {
  const marker = formats.length > 0
    ? new RegExp(`(?<![a-z])(${formats.map(f => f.replace(/\W/g, '\\$&')).join('|')})(?![a-z])`, 'gi')
    : null
  const noise = /\d+(\.\d+)?\s*(kbps|khz|bit)|版|形式|(?<![a-z])(ver|version|format)(?![a-z])/gi
  return dir
    .split('/')
    .map(segment => (marker
      ? segment.replace(marker, '')
      : segment).replace(noise, '').replace(/^[\s_\-.()[\]【】]+|[\s_\-.()[\]【】]+$/g, ''))
    .filter(Boolean)
    .join('/')
}

/**
 * The one track list: audio files aggregate by variant (folder path minus
 * format markers) and extension-stripped basename, in files-first natural
 * depth-first order. A later format fills the existing track without moving
 * its first-seen position. A file whose format slot is already taken keeps its
 * raw folder as variant, so nothing is overwritten.
 */
export function deriveTracks(tree: WorkContentDir): Track[] {
  const audio: WorkContentFile[] = []
  const lrcs: WorkContentFile[] = []
  for (const file of walkFiles(tree, true)) {
    if (file.kind === 'aud')
      audio.push(file)
    else if (file.kind === 'lrc')
      lrcs.push(file)
  }
  const priority = (name: string) => /\.vtt$/i.test(name)
    ? 0
    : /\.srt$/i.test(name)
      ? 1
      : 2
  lrcs.sort((a, b) => priority(a.name) - priority(b.name))
  const formats = [
    ...new Set(audio.flatMap(f => (f.format
      ? [f.format]
      : []))),
  ]
  const keyOf = (variant: string, stem: string) => (variant
    ? `${variant}/${stem}`
    : stem)
  interface Entry { stem: string, variant: string, files: Partial<Record<string, WorkContentFile>>, formats: string[] }
  const byKey = new Map<string, Entry>()
  for (const f of audio) {
    const stem = stemOf(f.name)
    let variant = variantOf(dirOf(f.rel_path), formats)
    if (f.format && byKey.get(keyOf(variant, stem))?.files[f.format])
      variant = dirOf(f.rel_path)
    const key = keyOf(variant, stem)
    const entry = byKey.get(key) ?? {
      stem,
      variant,
      files: {},
      formats: [],
    }
    if (f.format) {
      entry.files[f.format] = f
      if (!entry.formats.includes(f.format))
        entry.formats.push(f.format)
    }
    byKey.set(key, entry)
  }
  const lrcVariants = new Map(lrcs.map(lrc => [
    lrc,
    variantOf(dirOf(lrc.rel_path), formats),
  ]))
  return [...byKey].map(([key, entry]) => {
    const names = new Set([
      entry.stem,
      ...Object.values(entry.files).flatMap(file => (file
        ? [file.name]
        : [])),
    ])
    let matches = lrcs.filter(lrc => names.has(stemOf(lrc.name)))
    if (matches.length === 0) {
      matches = lrcs.filter(lrc => stemOf(lrc.name).replace(/\.(mp3|wav|flac|m4a|aac|ogg|opus)$/i, '') === entry.stem)
    }
    const lrc = matches.find(l => lrcVariants.get(l) === entry.variant) ?? matches[0]
    return {
      key,
      stem: entry.stem,
      variant: entry.variant,
      files: entry.files,
      formats: entry.formats,
      lrcRel: lrc?.rel_path ?? null,
      duration: Object.values(entry.files).find(f => f?.duration_sec != null)?.duration_sec ?? null,
    }
  })
}

/**
 * The copy a work plays and reads from: the online one in the library being
 * browsed, else the first online one, else the first. Copies of one work are
 * usually the same files stored twice, so the browsed library must not be
 * read through another library's copy when it holds its own.
 */
export function playableCopy(content: WorkContent | null, libraryId: string | null = null): WorkContentCopy | null {
  const copies = content?.copies ?? []
  const online = copies.filter(copy => copy.online)
  return online.find(copy => copy.library_id === libraryId) ?? online[0] ?? copies[0] ?? null
}

/**
 * The player's queue for starting at `tracks[start]`: one codec, one variant.
 * The codec is `fmt` when the start track has it, else the start track's first
 * format; the queue holds the tracks of the start track's variant that exist in
 * that codec, so continuous playback never changes codec or replays the same
 * track from a sibling variant. `index` is the start track's place in it.
 * Each entry carries its Rendition (the variant) and its place among all of
 * that Rendition's tracks, which the Listening Position records.
 * Each entry also carries its Timed Lyrics location in `lyrics.copyId`'s copy:
 * the manual pairing (by track index) first, then the automatic one.
 * Without an address resolver every entry plays silently.
 */
export function playQueue(
  tracks: readonly Track[],
  start: number,
  fmt: string,
  src?: (file: WorkContentFile) => string,
  lyrics?: { copyId: string, pairs?: Readonly<Record<number, string>> },
): { queue: QueueItem[], index: number, format: string | null } {
  const first = tracks[start]
  if (!first)
    return { queue: [], index: 0, format: null }
  const format = first.files[fmt]
    ? fmt
    : (first.formats[0] ?? null)
  const rendition = tracks.filter(t => t.variant === first.variant)
  const members = rendition.filter(t => format === null || t.files[format])
  const queue: QueueItem[] = members.map((track) => {
    const file = format === null
      ? undefined
      : track.files[format]
    const relPath = lyrics
      ? (lyrics.pairs?.[tracks.indexOf(track)] ?? track.lrcRel)
      : null
    return {
      key: track.key,
      title: track.stem,
      rendition: first.variant,
      index: rendition.indexOf(track),
      count: rendition.length,
      source: file && src
        ? {
            src: src(file),
            durationSec: file.duration_sec,
            format: file.format,
          }
        : undefined,
      lyrics: lyrics && relPath
        ? { copyId: lyrics.copyId, relPath }
        : undefined,
    }
  })
  return {
    queue,
    index: Math.max(members.indexOf(first), 0),
    format,
  }
}

/**
 * Where to resume: the most recently updated row with a position whose track
 * the copy still has. A Finished row has no position and an orphan no track,
 * so both fall through to the next row; null means start from track 0.
 */
export function resumePoint(
  rows: readonly WorkListening[],
  tracks: readonly Track[],
): { row: WorkListening, track: number, position: number } | null {
  const newestFirst = [...rows].sort((a, b) => (a.updated_at < b.updated_at
    ? 1
    : a.updated_at > b.updated_at
      ? -1
      : 0))
  for (const row of newestFirst) {
    const track = row.track_key === null || row.position_sec === null
      ? -1
      : tracks.findIndex(t => t.key === row.track_key)
    if (track >= 0)
      return { row, track, position: row.position_sec! }
  }
  return null
}

/** Every timed-lyrics file in the same files-first natural depth-first order as audio. */
export function lrcFilesOf(tree: WorkContentDir): WorkContentFile[] {
  return [
    ...walkFiles(tree, true),
  ].filter(f => f.kind === 'lrc')
}

/** The format labels a work's audio actually ships, for the browse chips. */
export function trackFormats(tracks: readonly Track[]): string[] {
  const seen: string[] = []
  for (const track of tracks) {
    for (const format of track.formats) {
      if (!seen.includes(format))
        seen.push(format)
    }
  }
  const priority = (format: string) => format === 'MP3'
    ? 0
    : format === 'WAV'
      ? 1
      : 2
  return seen.sort((a, b) => priority(a) - priority(b))
}

/**
 * The effective format of a work: the first preferred format it ships, or null
 * (no preference, or none of them shipped) meaning every format stays merged.
 */
export function pickFormat(formats: readonly string[], preference: readonly string[]): string | null {
  return preference.find(format => formats.includes(format)) ?? null
}

/* ── Raw text parsing ── */

export interface LrcLine {
  time: number
  /** WebVTT and SRT cues stop at this time; LRC stays until the next line. */
  endTime?: number
  text: string
  /** A full-line parenthetical is a sound effect: set smaller (v3's sfx). */
  sfx: boolean
}

/** `[mm:ss.xx]`-tagged lines; the first tag on a line wins, untagged lines skip. */
export function parseLrc(text: string): LrcLine[] {
  const lines: LrcLine[] = []
  for (const raw of text.split(/\r\n?|\n/)) {
    // One time is enough; any further tags on the line are dropped with it.
    const match = /\[(\d{1,2}):(\d{1,2}(?:\.\d+)?)\](?:\[[^\]]*\])*(.*)$/.exec(raw)
    if (!match)
      continue
    const seconds = Number(match[1]) * 60 + Number(match[2])
    // Word-timing tags (<mm:ss.xx>) are dropped; lines are not split per word.
    const body = match[3].replace(/<\d{1,2}:\d{1,2}(?:\.\d+)?>/g, '').trim()
    if (body === '')
      continue
    lines.push({
      time: seconds,
      text: body,
      sfx: body.startsWith('（'),
    })
  }
  return lines.sort((a, b) => a.time - b.time)
}

/** A cue's timing row; `-->` between anything but timestamps stays text. */
const cueTiming = /^\s*(\d+:[\d:.,]+)[ \t]+-->[ \t]+(\d+:[\d:.,]+)(?:[ \t].*)?$/

/**
 * Timed text for the LISTEN pane. WebVTT and SRT share one lenient cue reader:
 * transcription tools misspell the WEBVTT header and mix the two timestamp
 * styles, so only a valid timing row makes a cue. Styling tags are dropped.
 */
export function parseLyrics(text: string, relPath: string): LrcLine[] {
  if (!/\.(?:vtt|srt)$/i.test(relPath))
    return parseLrc(text)
  const source = text.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n')
  const lines: LrcLine[] = []
  for (const block of source.split(/\n(?:[ \t]*\n)+/)) {
    const rows = block.split('\n')
    const timings = rows.flatMap((row, i) => (cueTiming.test(row)
      ? [i]
      : []))
    // Rows above the first timing row are a cue number, a header missing its blank line, or a comment.
    if (rows.slice(0, timings[0]).some(row => /^(?:NOTE(?:[ \t]|$)|STYLE$|REGION$)/.test(row)))
      continue
    // Cues missing the blank line between them share a block.
    for (const [n, timing] of timings.entries()) {
      const match = cueTiming.exec(rows[timing])!
      const time = cueTime(match[1])
      const endTime = cueTime(match[2])
      if (time === null || endTime === null || endTime <= time)
        continue
      const next = timings[n + 1]
      const content = rows.slice(timing + 1, next)
      // The next cue's number is not this cue's text.
      if (next !== undefined && /^\s*\d+\s*$/.test(content.at(-1) ?? ''))
        content.pop()
      // Strip cue tags before decoding entities; escaped angle brackets remain text.
      const body = content.join('\n').replace(/<[^>]*>|\{\\[^}]*\}/g, '').replace(
        /&(amp|lt|gt|nbsp|lrm|rlm);/g,
        (_, entity: string) => ({
          amp: '&',
          lt: '<',
          gt: '>',
          nbsp: '\u00A0',
          lrm: '\u200E',
          rlm: '\u200F',
        })[entity]!,
      ).trim()
      if (body) {
        lines.push({
          time,
          endTime,
          text: body,
          sfx: body.startsWith('（'),
        })
      }
    }
  }
  lines.sort((a, b) => a.time - b.time)
  // Overlaps are mostly mistimed cues, so a cue ends when the next one starts.
  return lines.map((line, i) => ({
    ...line,
    endTime: Math.min(line.endTime!, lines[i + 1]?.time ?? Infinity),
  }))
}

function cueTime(value: string): number | null {
  const match = /^(?:(\d+):)?([0-5]\d):([0-5]\d)[.,](\d{1,3})$/.exec(value)
  return match
    ? Number(match[1] ?? 0) * 3600 + Number(match[2]) * 60 + Number(match[3]) + Number(`0.${match[4]}`)
    : null
}

export type ScriptLine = { kind: 'scene', text: string } | { kind: 'sfx', text: string } | { kind: 'sp', text: string }

/**
 * A script's only structure is its typography: 【…】 heads a scene, a full-line
 * （…） is a sound effect, everything else is numbered speech.
 */
export function parseTxt(text: string): ScriptLine[] {
  const lines: ScriptLine[] = []
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (line === '')
      continue
    if (line.startsWith('【') && line.endsWith('】')) {
      lines.push({
        kind: 'scene',
        text: line.slice(1, -1),
      })
    }
    else if (line.startsWith('（') && line.endsWith('）')) {
      lines.push({
        kind: 'sfx',
        text: line.slice(1, -1),
      })
    }
    else {
      lines.push({ kind: 'sp', text: line })
    }
  }
  return lines
}

/* ── Telemetry formatting ── */

/** `mm:ss`. */
export function fmtT(seconds: number): string {
  return `${String(Math.floor(seconds / 60)).padStart(2, '0')}:${String(Math.floor(seconds % 60)).padStart(2, '0')}`
}

/** `HhMMm` over an hour, else mm:ss (v3's bay summary). */
export function fmtLong(seconds: number): string {
  return seconds >= 3600
    ? `${Math.floor(seconds / 3600)}H${String(Math.floor((seconds % 3600) / 60)).padStart(2, '0')}M`
    : fmtT(seconds)
}

/** Bytes as `6.2K` / `212M`, the size column's vocabulary. */
export function fmtSize(bytes: number): string {
  if (bytes >= 1024 * 1024 * 1024)
    return `${(bytes / 1024 / 1024 / 1024).toFixed(1)}G`
  if (bytes >= 1024 * 1024)
    return `${(bytes / 1024 / 1024).toFixed(1)}M`
  if (bytes >= 1024)
    return `${(bytes / 1024).toFixed(1)}K`
  return String(bytes)
}

/** `YYYY.MM.DD` from the catalog's `YYYY-MM-DD`, or the em-dash when unknown. */
export function dottedDate(value: string | null): string {
  return value
    ? value.replaceAll('-', '.')
    : '—'
}

/** The file-kind glyph of the browser rows (v3). */
export function kindGlyph(kind: WorkFileKind | 'dir'): string {
  return {
    dir: '▸',
    aud: '♪',
    img: '▢',
    txt: '¶',
    lrc: '¶',
    vid: '▶',
    bin: '◇',
  }[kind]
}

/** The file-row INFO of one audio file: its duration and its format label. */
export function audioInfo(f: WorkContentFile): string {
  const label = f.format
    ? `${f.format}${f.bitrate
      ? ` ${Math.round(f.bitrate / 1000)}K`
      : ''}`
    : ''
  return f.duration_sec !== null
    ? `${fmtT(f.duration_sec)} · ${label}`
    : label
}
