import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import './style.css'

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
