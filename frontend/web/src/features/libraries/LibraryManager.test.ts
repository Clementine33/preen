import type { Library } from '@/lib/api/types'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { desktopAdapterKey } from '@/lib/desktop/desktop-adapter'
import LibraryManager from './LibraryManager.vue'

const library: Library = {
  id: 'a',
  name: '库',
  root_path: '/m/a',
  created_at: '',
  updated_at: '',
  last_scan_at: null,
  last_scan_status: '',
  last_scan_error: '',
  intake_metadata_refresh: false,
  intake_rename: false,
  intake_enabled_at: null,
  storage_class: 'ssd',
  remote: false,
  auto_scan: true,
  catch_up_pending: false,
}

const hostAdapter = {
  platform: 'browser',
  lyricsWindow: false,
  openLyricsWindow: async () => null,
  resolveApi: async () => ({ baseUrl: '', token: null }),
}
function globalFor(extra: object = {}) {
  return {
    provide: {
      [desktopAdapterKey as symbol]: {
        ...hostAdapter,
        ...extra,
      },
    },
  }
}

afterEach(() => document.body.replaceChildren())
enableAutoUnmount(afterEach)

async function attach(props: { open: boolean, library?: Library, isDefault?: boolean, error?: string | null }, extra: object = {}) {
  const wrapper = mount(LibraryManager, {
    props,
    global: globalFor(extra),
    attachTo: document.body,
  })
  await flushPromises()
  return wrapper
}
const ssdInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-ssd"]')!

describe('libraryManager storage class', () => {
  it('starts from the library and saves the toggled class with the rest', async () => {
    const wrapper = await attach({ open: true, library })
    expect(ssdInput().checked).toBe(true)

    ssdInput().click()
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(wrapper.emitted('save')).toEqual([
      [
        {
          name: '库',
          root_path: '/m/a',
          storage_class: 'hdd',
          remote: false,
          auto_scan: true,
          is_default: false,
          changes: { storage_class: 'hdd' },
          committed: expect.any(Function),
        },
      ],
    ])
  })

  it('locks the root of an existing library and leaves a new one editable', async () => {
    await attach({ open: true, library })
    expect(document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!.readOnly).toBe(true)
    expect(document.body.textContent).not.toContain('选择文件夹')
    await attach({ open: true })
    expect(document.querySelectorAll<HTMLInputElement>('[data-testid="library-root"]')[1].readOnly).toBe(false)
  })

  it('hides the folder picker and says to type a server path when the host cannot pick folders', async () => {
    await attach({ open: true })
    expect(document.body.textContent).not.toContain('选择文件夹')
    expect(document.body.textContent).toContain('Preen 服务所在机器上的路径')
  })

  it('offers the folder picker when the host can pick folders', async () => {
    await attach({ open: true }, {
      pickFolder: async () => '/picked',
    })
    expect(document.body.textContent).toContain('选择文件夹或直接粘贴路径')
    const button = [
      ...document.querySelectorAll('button'),
    ].find(b => b.textContent?.includes('选择文件夹'))!
    button.click()
    await flushPromises()
    expect(document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!.value).toBe('/picked')
  })

  it('disables the picker while saving and drops a folder picked after the create became an edit', async () => {
    let resolvePick!: (path: string) => void
    const wrapper = await attach({ open: true }, {
      pickFolder: () => new Promise<string>((resolve) => { resolvePick = resolve }),
    })
    const button = () => [
      ...document.querySelectorAll('button'),
    ].find(b => b.textContent?.includes('选择文件夹'))
    button()!.click()
    await wrapper.setProps({ saving: true })
    expect(button()!.disabled).toBe(true)
    await wrapper.setProps({ saving: false, library })
    resolvePick('/late')
    await flushPromises()
    expect(document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!.value).toBe('/m/a')
  })

  it('defaults a new library to HDD', async () => {
    await attach({ open: true })
    expect(ssdInput().checked).toBe(false)
  })
})

describe('libraryManager remote and automatic scan', () => {
  const remoteInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!
  const autoScanInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-auto-scan"]')!

  it('starts from the library and saves both toggled settings with the rest', async () => {
    const wrapper = await attach({
      open: true,
      library: { ...library, remote: true, auto_scan: false },
    })
    expect(remoteInput().checked).toBe(true)
    expect(autoScanInput().checked).toBe(false)
    expect(document.body.textContent).toContain('漏标会让库存静默落后')

    remoteInput().click()
    autoScanInput().click()
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(wrapper.emitted('save')![0]![0]).toMatchObject({
      remote: false,
      auto_scan: true,
      changes: { remote: false, auto_scan: true },
    })
  })

  it('defaults a new library to local with automatic scans', async () => {
    await attach({ open: true })
    expect(remoteInput().checked).toBe(false)
    expect(autoScanInput().checked).toBe(true)
  })
})

describe('libraryManager default library', () => {
  const defaultInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-default"]')

  it('starts from whether the library is the default and saves the toggled choice', async () => {
    const wrapper = await attach({ open: true, library, isDefault: true })
    expect(defaultInput()!.checked).toBe(true)

    defaultInput()!.click()
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(wrapper.emitted('save')).toEqual([
      [
        {
          name: '库',
          root_path: '/m/a',
          storage_class: 'ssd',
          remote: false,
          auto_scan: true,
          is_default: false,
          changes: {},
          committed: expect.any(Function),
        },
      ],
    ])
  })

  it('offers no default choice for a library that does not exist yet', async () => {
    const wrapper = await attach({ open: true })
    expect(defaultInput()).toBeNull()

    document.querySelector<HTMLInputElement>('#library-name')!.value = 'x'
    document.querySelector<HTMLInputElement>('#library-name')!.dispatchEvent(new Event('input'))
    document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!.value = '/x'
    document.querySelector<HTMLInputElement>('[data-testid="library-root"]')!.dispatchEvent(new Event('input'))
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(wrapper.emitted('save')![0]![0]).not.toHaveProperty('is_default')
    expect(wrapper.emitted('save')![0]![0]).not.toHaveProperty('changes')
  })
})

describe('libraryManager omits intake switches', () => {
  it('keeps intake switches out of the library edit dialog', async () => {
    await attach({ open: true, library })
    expect(document.querySelector('[data-testid="library-intake-metadata"]')).toBeNull()
    expect(document.querySelector('[data-testid="library-intake-rename"]')).toBeNull()
  })
})

describe('libraryManager unsaved edits', () => {
  const nameInput = () => document.querySelector<HTMLInputElement>('#library-name')!
  const remoteInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-remote"]')!

  it('keeps edits across a refetch of the same library and resets on another library or reopen', async () => {
    const wrapper = await attach({ open: true, library })
    nameInput().value = '改名'
    nameInput().dispatchEvent(new Event('input'))
    remoteInput().click()
    await flushPromises()

    await wrapper.setProps({
      library: { ...library, last_scan_at: '2026-01-01T00:00:00Z', catch_up_pending: true },
    })
    expect(nameInput().value).toBe('改名')
    expect(remoteInput().checked).toBe(true)

    await wrapper.setProps({
      library: { ...library, id: 'b', name: '乙' },
    })
    expect(nameInput().value).toBe('乙')
    expect(remoteInput().checked).toBe(false)

    nameInput().value = '改名'
    nameInput().dispatchEvent(new Event('input'))
    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true })
    expect(nameInput().value).toBe('乙')
  })
})
