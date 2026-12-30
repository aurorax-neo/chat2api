import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import './style.css'

// 部署更新后若旧页面请求失效的动态 chunk，自动刷新页面恢复（15 秒限流防无限刷新循环）
window.addEventListener('vite:preloadError', () => {
  const key = 'chat2api_preload_reload_ts'
  const last = Number(sessionStorage.getItem(key) || 0)
  const now = Date.now()
  if (now - last > 15_000) {
    sessionStorage.setItem(key, String(now))
    window.location.reload()
  }
})

// 防止在页面滚动时滚轮静默修改聚焦的 number 输入框数值
window.addEventListener(
  'wheel',
  () => {
    const active = document.activeElement
    if (active instanceof HTMLInputElement && active.type === 'number') {
      active.blur()
    }
  },
  { passive: true },
)

const app = createApp(App)
app.use(createPinia())
app.use(router)
app.mount('#app')
