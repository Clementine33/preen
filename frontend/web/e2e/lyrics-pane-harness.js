import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { createPinia } from 'pinia'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import ToastHost from '../src/components/layout/ToastHost.vue'
import { useToast } from '../src/composables/use-toast'
import { apiClientKey } from '../src/lib/api/client'
import WorkDetailPage from '../src/pages/WorkDetailPage.vue'
import { usePlayerStore } from '../src/stores/player'
import { useWorkDetailStore } from '../src/stores/work-detail'
import { sampleWorkContent } from '../src/test/work-content-fixture'
import { makeWorkDetail } from '../src/test/work-fixture'
import '../src/style.css'

// The real detail page over the sample work; every lyric file starts at 45s.
const lrc = Array.from({ length: 80 }, (_, i) => {
  const t = 45 + i * 6
  return `[${String(Math.floor(t / 60)).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}]台詞 ${i}`
}).join('\n')
const answers = {
  getWork: async () => makeWorkDetail(),
  getWorkContent: async rj => sampleWorkContent(rj),
  getWorkText: async () => lrc,
  workFileUrl: () => '/none.mp3',
}
const api = new Proxy(answers, {
  get: (target, key) => target[key] ?? (async () => { throw new Error(`unstubbed ${String(key)}`) }),
})

const stub = {
  render: () => null,
}
const router = createRouter({
  history: createMemoryHistory(),
  routes: [
    { path: '/works', name: 'works', component: stub },
    { path: '/works/:rj', name: 'work-detail', component: WorkDetailPage },
    { path: '/worksets/:libraryId', name: 'workbench-overview', component: stub },
    { path: '/worksets/:libraryId/f/:dirId', name: 'overview-files', component: stub },
  ],
})
const pinia = createPinia()
window.detail = useWorkDetailStore(pinia)
window.player = usePlayerStore(pinia)
window.toast = useToast()
// Navigate before installing the router: install itself would go to the history's own start.
router.push('/works/RJ01000001').then(() => {
  createApp({
    render: () => h('div', { style: 'height: 100dvh' }, [
      h(RouterView),
      h(ToastHost),
    ]),
  })
    .provide(apiClientKey, api)
    .use(pinia)
    .use(router)
    .use(VueQueryPlugin, {
      queryClient: new QueryClient({
        defaultOptions: {
          queries: { retry: false },
        },
      }),
    })
    .mount('#app')
})
