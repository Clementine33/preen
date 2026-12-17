import { createPinia } from 'pinia'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import ToastHost from '../src/components/layout/ToastHost.vue'
import { useToast } from '../src/composables/use-toast'
import PlayerBar from '../src/features/works/PlayerBar.vue'
import { usePlayerStore } from '../src/stores/player'
import '../src/style.css'

// The bar at the foot of a page, paused in the middle of a track, with a toast above it.
const app = createApp({
  render: () => h('div', { style: 'display: grid; grid-template-rows: minmax(0, 1fr) auto; height: 100dvh' }, [
    h('div'),
    h(PlayerBar),
    h(ToastHost),
  ]),
})
app.use(createPinia()).use(createRouter({
  history: createMemoryHistory(),
  routes: [
    {
      path: '/:path(.*)*',
      component: {
        render: () => null,
      },
    },
  ],
}))
const player = usePlayerStore()
player.play('RJ01234567', [
  { title: '01' },
  { title: '02' },
  { title: '03' },
], 1)
player.togglePause()
player.duration = 200
app.mount('#app')
useToast().show({ text: '已从收藏夹移除' })
