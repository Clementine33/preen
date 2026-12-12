import type { TreeNode } from '@/lib/api/types'
import { describe, expect, it } from 'vitest'
import { classifyTreeFile, computeTreeStats, joinCopyPath } from './tree-stats'

function dir(name: string, relPath: string, children: TreeNode[] = []): TreeNode {
  return {
    name,
    path: `/music/${relPath}`,
    rel_path: relPath,
    type: 'dir',
    format: '',
    bitrate: null,
    children,
  }
}

function file(name: string, relPath: string, format = '', size = 0): TreeNode {
  return {
    name,
    path: `/music/${relPath}`,
    rel_path: relPath,
    type: 'file',
    format,
    bitrate: format.startsWith('audio/') || ['flac', 'mp3', 'wav', 'm4a'].includes(format)
      ? 320000
      : null,
    size,
  }
}

describe('classifyTreeFile', () => {
  it('classifies real backend MIME strings without misreading non-audio files as audio', () => {
    expect(classifyTreeFile('01.mp3', 'audio/mpeg')).toEqual({ kind: 'audio', label: 'MP3', bucket: 'MP3' })
    expect(classifyTreeFile('01.flac', 'audio/flac')).toEqual({ kind: 'audio', label: 'FLAC', bucket: 'FLAC' })
    expect(classifyTreeFile('01.m4a', 'audio/mp4')).toEqual({ kind: 'audio', label: 'M4A', bucket: 'M4A' })
    expect(classifyTreeFile('01.wav', 'audio/vnd.wave; charset=binary')).toEqual({ kind: 'audio', label: 'WAV', bucket: 'WAV' })
    expect(classifyTreeFile('cover.jpg', 'image/jpeg')).toEqual({ kind: 'image', label: 'JPG', bucket: 'IMG' })
    expect(classifyTreeFile('cg.png', 'image/png')).toEqual({ kind: 'image', label: 'PNG', bucket: 'IMG' })
    expect(classifyTreeFile('script.txt', 'text/plain; charset=utf-8')).toEqual({ kind: 'text', label: 'TXT', bucket: 'TXT' })
    expect(classifyTreeFile('booklet.pdf', 'application/pdf')).toEqual({ kind: 'text', label: 'PDF', bucket: 'TXT' })
    expect(classifyTreeFile('bonus.mp4', 'video/mp4')).toEqual({ kind: 'video', label: 'MP4', bucket: 'VID' })
    expect(classifyTreeFile('bonus.mp4', 'audio/mp4')).toEqual({ kind: 'video', label: 'MP4', bucket: 'VID' })
    expect(classifyTreeFile('track.vtt', 'text/vtt')).toEqual({ kind: 'lyrics', label: 'VTT', bucket: 'LRC' })
    expect(classifyTreeFile('._01.mp3', 'audio/mpeg')).toEqual({ kind: 'other', label: '', bucket: 'OTHER' })
    expect(classifyTreeFile('readme.日本語', '')).toEqual({ kind: 'other', label: '', bucket: 'OTHER' })
  })

  it('supports short format tokens used in unit fixtures', () => {
    expect(classifyTreeFile('track', 'mpeg')).toEqual({ kind: 'audio', label: 'MP3', bucket: 'MP3' })
    expect(classifyTreeFile('01.flac', 'flac')).toEqual({ kind: 'audio', label: 'FLAC', bucket: 'FLAC' })
  })
})

describe('computeTreeStats', () => {
  it('returns zeroed stats for null or empty trees', () => {
    expect(computeTreeStats(null)).toEqual({
      totalBytes: 0,
      fileCount: 0,
      dirCount: 0,
      audioCount: 0,
      formats: [],
    })

    expect(computeTreeStats(dir('empty', ''))).toEqual({
      totalBytes: 0,
      fileCount: 0,
      dirCount: 0,
      audioCount: 0,
      formats: [],
    })
  })

  it('counts only true audio files in audioCount and aggregates MIME-typed non-audio files cleanly', () => {
    const root = dir('RJ01000001', '', [
      dir('WAV', 'WAV', [
        file('01.wav', 'WAV/01.wav', 'audio/wav', 2000),
        file('02.wav', 'WAV/02.wav', 'audio/vnd.wave', 3000),
      ]),
      dir('MP3', 'MP3', [
        file('01.mp3', 'MP3/01.mp3', 'audio/mpeg', 500),
        file('02.mp3', 'MP3/02.mp3', 'audio/mpeg', 600),
        file('03.mp3', 'MP3/03.mp3', 'audio/mpeg', 700),
      ]),
      file('cover.JPG', 'cover.JPG', 'image/jpeg', 400),
      file('readme.txt', 'readme.txt', 'text/plain', 100),
      file('booklet.pdf', 'booklet.pdf', 'application/pdf', 100),
      file('track01.lrc', 'track01.lrc', '', 50),
      file('bonus.mp4', 'bonus.mp4', 'video/mp4', 1200),
      file('._01.mp3', '._01.mp3', '', 20),
      file('a.jpg', 'a.jpg', 'image/jpeg', 100),
      file('b.png', 'b.png', 'image/png', 100),
      file('c.webp', 'c.webp', 'image/webp', 100),
    ])

    const stats = computeTreeStats(root)
    expect(stats.dirCount).toBe(2)
    expect(stats.fileCount).toBe(14)
    expect(stats.audioCount).toBe(5)
    expect(stats.totalBytes).toBe(8970)
    expect(stats.formats).toEqual([
      {
        label: 'MP3',
        count: 3,
        bytes: 1800,
        isAudio: true,
      },
      {
        label: 'WAV',
        count: 2,
        bytes: 5000,
        isAudio: true,
      },
      {
        label: 'IMG',
        count: 4,
        bytes: 700,
        isAudio: false,
      },
      {
        label: 'TXT',
        count: 2,
        bytes: 200,
        isAudio: false,
      },
      {
        label: 'VID',
        count: 1,
        bytes: 1200,
        isAudio: false,
      },
      {
        label: 'LRC',
        count: 1,
        bytes: 50,
        isAudio: false,
      },
      {
        label: 'OTHER',
        count: 1,
        bytes: 20,
        isAudio: false,
      },
    ])
  })
})

describe('joinCopyPath', () => {
  it('returns null when either rootPath or memberPath is missing', () => {
    expect(joinCopyPath(null, 'album')).toBeNull()
    expect(joinCopyPath('/music', null)).toBeNull()
    expect(joinCopyPath('', 'album')).toBeNull()
  })

  it('preserves POSIX and Windows path separators', () => {
    expect(joinCopyPath('/music/', 'circle/RJ01000001')).toBe('/music/circle/RJ01000001')
    expect(joinCopyPath('D:\\Audio\\', 'circle/RJ01000001')).toBe('D:\\Audio\\circle\\RJ01000001')
  })
})
