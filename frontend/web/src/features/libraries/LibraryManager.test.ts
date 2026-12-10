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
          is_default: false,
          intake_metadata_refresh: false,
          intake_rename: false,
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

  it('defaults a new library to HDD', async () => {
    await attach({ open: true })
    expect(ssdInput().checked).toBe(false)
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
          is_default: false,
          intake_metadata_refresh: false,
          intake_rename: false,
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
  })
})

describe('libraryManager intake switches', () => {
  const metadataInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-intake-metadata"]')
  const renameInput = () => document.querySelector<HTMLInputElement>('[data-testid="library-intake-rename"]')

  it('shows both switches off by default and saves the toggled one', async () => {
    const wrapper = await attach({ open: true, library })
    expect(document.body.textContent).toContain('入库整理')
    expect(metadataInput()!.checked).toBe(false)
    expect(renameInput()!.checked).toBe(false)

    renameInput()!.click()
    document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flushPromises()
    expect(wrapper.emitted('save')![0]![0]).toMatchObject({
      intake_metadata_refresh: false,
      intake_rename: true,
    })
  })

  it('starts from the library\'s stored switches', async () => {
    await attach({
      open: true,
      library: { ...library, intake_metadata_refresh: true },
    })
    expect(metadataInput()!.checked).toBe(true)
    expect(renameInput()!.checked).toBe(false)
  })

  it('offers no switches for a library that does not exist yet', async () => {
    await attach({ open: true })
    expect(metadataInput()).toBeNull()
  })

  it('shows the server refusal inside the dialog', async () => {
    await attach({ open: true, library, error: '入库整理需要最近一次扫描成功' })
    expect(document.querySelector('[data-testid="library-error"]')!.textContent).toContain('最近一次扫描成功')
  })
})
