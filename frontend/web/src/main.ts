import { isCancelledError, VueQueryPlugin } from '@tanstack/vue-query'
import { createPinia } from 'pinia'
import { createApp } from 'vue'
import App from './App.vue'
import { redirectToLogin } from './app/auth-navigation'
import { installNavMemory } from './app/route-params'
import { router } from './app/router'
import { useToast } from './composables/use-toast'
import { ApiClient, apiClientKey, ApiError } from './lib/api/client'
import { desktopAdapterKey } from './lib/desktop/desktop-adapter'
import { createDesktopAdapter } from './lib/desktop/host-adapter'
import { createAppQueryClient } from './queries/query-client'
import { useLibraryUiStore } from './stores/library-ui'
// Fonts are bundled, not fetched from a CDN (ADR 0018); the CSS is sliced by
// unicode-range, so only the slices a page uses are requested.
import '@fontsource-variable/noto-sans-sc'
import '@fontsource-variable/noto-serif-sc'
import '@fontsource/ibm-plex-mono/latin-400.css'
import '@fontsource/ibm-plex-mono/latin-500.css'
import '@fontsource/ibm-plex-mono/latin-600.css'
import '@fontsource/ibm-plex-mono/latin-700.css'
import './style.css'

// Last line of defence for an error no caller handled: an API refusal keeps its
// message, anything else gets a generic one. Cancellation and an expired
// session (which navigates to login) are not failures to report.
function reportUnhandled(error: unknown): void {
  if (isCancelledError(error) || (error instanceof DOMException && error.name === 'AbortError'))
    return
  if (error instanceof ApiError && error.status === 401)
    return
  console.error(error)
  useToast().show({
    text: error instanceof ApiError
      ? error.message
      : '发生意外错误，请刷新页面重试',
  })
}

async function bootstrap() {
  window.addEventListener('unhandledrejection', (event) => { reportUnhandled(event.reason) })
  window.addEventListener('pageshow', (event) => {
    if (event.persisted)
      location.reload()
  })
  const desktopAdapter = await createDesktopAdapter()
  const apiClient = new ApiClient({
    ...await desktopAdapter.resolveApi(),
    onUnauthorized: desktopAdapter.platform === 'browser'
      ? redirectToLogin
      : undefined,
  })
  const app = createApp(App)
  app.config.errorHandler = reportUnhandled

  app.provide(desktopAdapterKey, desktopAdapter)
  app.provide(apiClientKey, apiClient)
  const pinia = createPinia()
  app.use(pinia)
  // Before the router starts, so the first navigation is remembered too.
  installNavMemory(router, useLibraryUiStore(pinia))
  app
    .use(router)
    .use(VueQueryPlugin, {
      queryClient: createAppQueryClient(),
    })
    .mount('#app')
}

// The desktop Lyrics Window and its unlock chip are bare views of their own: no client, store, router or adapter.
if (location.pathname === '/lyrics-window') {
  void import('./lib/desktop/lyrics-window-entry').then((entry) => { entry.mountLyricsWindow() })
}
else if (location.pathname === '/lyrics-unlock') {
  void import('./lib/desktop/lyrics-unlock-entry').then((entry) => { entry.mountLyricsUnlock() })
}
else {
  void bootstrap()
}
