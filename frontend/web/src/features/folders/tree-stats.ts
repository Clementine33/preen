import type { TreeNode } from '@/lib/api/types'

export type TreeFileKind = 'audio' | 'image' | 'video' | 'lyrics' | 'text' | 'other'

export interface TreeFileInfo {
  kind: TreeFileKind
  /** Short ASCII format label for table display (e.g. MP3, FLAC, JPG, LRC). */
  label: string
  /** Aggregation bucket for INVENTORY (e.g. MP3, FLAC, IMG, VID, LRC, TXT, OTHER). */
  bucket: string
}

export interface FormatCount {
  label: string
  count: number
  bytes: number
  isAudio: boolean
}

export interface TreeStats {
  totalBytes: number
  fileCount: number
  dirCount: number
  audioCount: number
  formats: FormatCount[]
}

const AUDIO_EXTS = new Set([
  'mp3',
  'flac',
  'wav',
  'm4a',
  'aac',
  'ogg',
  'opus',
  'wma',
  'aiff',
  'alac',
])
const IMAGE_EXTS = new Set([
  'jpg',
  'jpeg',
  'png',
  'webp',
  'gif',
  'bmp',
  'avif',
  'svg',
])
const LYRICS_EXTS = new Set(['lrc', 'vtt', 'srt', 'ass'])
const TEXT_EXTS = new Set([
  'txt',
  'md',
  'pdf',
  'rtf',
  'doc',
  'docx',
])
const VIDEO_EXTS = new Set([
  'mp4',
  'm4v',
  'mkv',
  'webm',
  'mov',
  'avi',
])

const AUDIO_FORMAT_LABELS: Record<string, string> = {
  'audio/mpeg': 'MP3',
  'audio/mp3': 'MP3',
  'mpeg': 'MP3',
  'audio/mp4': 'M4A',
  'audio/x-m4a': 'M4A',
  'audio/wav': 'WAV',
  'audio/x-wav': 'WAV',
  'audio/vnd.wave': 'WAV',
  'audio/flac': 'FLAC',
  'audio/x-flac': 'FLAC',
  'audio/ogg': 'OGG',
  'audio/opus': 'OPUS',
  'audio/aac': 'AAC',
}

const KIND_BUCKETS: Record<Exclude<TreeFileKind, 'audio'>, string> = {
  image: 'IMG',
  video: 'VID',
  lyrics: 'LRC',
  text: 'TXT',
  other: 'OTHER',
}

function fileExt(name: string): string {
  const dot = name.lastIndexOf('.')
  if (dot <= 0 || dot === name.length - 1)
    return ''
  return name.slice(dot + 1).toLowerCase()
}

function classifyKind(ext: string, fmt: string): TreeFileKind {
  if (LYRICS_EXTS.has(ext))
    return 'lyrics'
  if (VIDEO_EXTS.has(ext))
    return 'video'
  if (TEXT_EXTS.has(ext))
    return 'text'
  if (fmt.startsWith('audio/'))
    return 'audio'
  if (fmt.startsWith('image/'))
    return 'image'
  if (fmt.startsWith('video/'))
    return 'video'
  if (fmt.startsWith('text/') || fmt === 'application/pdf')
    return 'text'
  if (AUDIO_EXTS.has(fmt) || fmt === 'mpeg')
    return 'audio'
  if (IMAGE_EXTS.has(ext))
    return 'image'
  if (AUDIO_EXTS.has(ext))
    return 'audio'
  return 'other'
}

function audioLabel(ext: string, fmt: string): string {
  if (AUDIO_EXTS.has(ext))
    return ext.toUpperCase()
  const mapped = AUDIO_FORMAT_LABELS[fmt]
  if (mapped)
    return mapped
  const raw = fmt.includes('/')
    ? fmt.slice(fmt.indexOf('/') + 1)
    : fmt
  const upper = raw.toUpperCase()
  return /^[A-Z0-9]{1,6}$/.test(upper)
    ? upper
    : 'AUDIO'
}

/**
 * Classifies one member tree file from its basename and backend-stored format
 * (which may be a MIME type such as `image/jpeg` or `audio/mpeg`, a short
 * format token, or empty). Mirrors `backend/go/internal/works/content.go`.
 */
export function classifyTreeFile(name: string, format = ''): TreeFileInfo {
  if (name.startsWith('._'))
    return { kind: 'other', label: '', bucket: 'OTHER' }

  const ext = fileExt(name)
  const fmt = format.split(';')[0].trim().toLowerCase()
  const kind = classifyKind(ext, fmt)

  if (kind === 'audio') {
    const label = audioLabel(ext, fmt)
    return { kind, label, bucket: label }
  }

  const label = /^[a-z0-9]{1,6}$/.test(ext)
    ? ext.toUpperCase()
    : ''
  return {
    kind,
    label,
    bucket: KIND_BUCKETS[kind],
  }
}

/**
 * Summarizes size, entry counts and format breakdown across one member's
 * scanned tree (the member root itself is not counted in `dirCount`).
 */
export function computeTreeStats(root: TreeNode | null): TreeStats {
  if (!root) {
    return {
      totalBytes: 0,
      fileCount: 0,
      dirCount: 0,
      audioCount: 0,
      formats: [],
    }
  }

  let totalBytes = 0
  let fileCount = 0
  let dirCount = 0
  let audioCount = 0
  const buckets = new Map<string, FormatCount>()

  const addFormat = (label: string, isAudio: boolean, size: number) => {
    const existing = buckets.get(label)
    if (existing) {
      existing.count += 1
      existing.bytes += size
    }
    else {
      buckets.set(label, {
        label,
        count: 1,
        bytes: size,
        isAudio,
      })
    }
  }

  const walk = (nodes: TreeNode[] | undefined) => {
    for (const node of nodes ?? []) {
      if (node.type === 'dir') {
        dirCount += 1
        walk(node.children)
      }
      else {
        const size = node.size ?? 0
        totalBytes += size
        fileCount += 1
        const info = classifyTreeFile(node.name, node.format ?? '')
        const isAudio = info.kind === 'audio'
        if (isAudio)
          audioCount += 1
        addFormat(info.bucket, isAudio, size)
      }
    }
  }

  walk(root.children)

  const formats = [
    ...buckets.values(),
  ].sort((a, b) => {
    if (a.isAudio !== b.isAudio) {
      return a.isAudio
        ? -1
        : 1
    }
    if (a.count !== b.count)
      return b.count - a.count
    if (a.bytes !== b.bytes)
      return b.bytes - a.bytes
    return a.label < b.label
      ? -1
      : a.label > b.label
        ? 1
        : 0
  })

  return {
    totalBytes,
    fileCount,
    dirCount,
    audioCount,
    formats,
  }
}

/**
 * Joins a library root path and a library-relative member path using the
 * separator style already carried by `rootPath`.
 */
export function joinCopyPath(
  rootPath: string | null | undefined,
  memberPath: string | null | undefined,
): string | null {
  if (!rootPath || !memberPath)
    return null
  const sep = rootPath.includes('\\') && !rootPath.includes('/')
    ? '\\'
    : '/'
  return [
    rootPath.replace(/[\\/]+$/, ''),
    ...memberPath.split('/').filter(Boolean),
  ].join(sep)
}
