import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: '../../app/webui/dist',
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['vue', 'vue-router', 'pinia'],
          charts: ['chart.js', 'vue-chartjs'],
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://127.0.0.1:3040', changeOrigin: true },
      '/v1': { target: 'http://127.0.0.1:3040', changeOrigin: true },
      '/health': { target: 'http://127.0.0.1:3040', changeOrigin: true },
      '/setup': { target: 'http://127.0.0.1:3040', changeOrigin: true },
    },
  },
})
