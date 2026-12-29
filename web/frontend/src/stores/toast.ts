import { defineStore } from 'pinia'
import { ref } from 'vue'

export interface ToastItem {
  id: number
  type: 'success' | 'error' | 'warning' | 'info'
  message: string
}

let seq = 1

export const useToastStore = defineStore('toast', () => {
  const items = ref<ToastItem[]>([])

  function push(type: ToastItem['type'], message: string, duration = 3500) {
    const id = seq++
    items.value.push({ id, type, message })
    if (duration > 0) {
      setTimeout(() => remove(id), duration)
    }
  }

  function remove(id: number) {
    items.value = items.value.filter((t) => t.id !== id)
  }

  return {
    items,
    remove,
    success: (msg: string) => push('success', msg, 3500),
    error: (msg: string) => push('error', msg, 6500),
    warning: (msg: string) => push('warning', msg, 4500),
    info: (msg: string) => push('info', msg, 3500),
  }
})
