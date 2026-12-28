import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'node:path'

export default defineConfig({
  plugins: [react()],
  base: '/admin/assets/',
  build: {
    outDir: path.resolve(__dirname, '../../app/adminui/static'),
    emptyOutDir: true,
    manifest: false,
    assetsDir: '',
    rollupOptions: {
      output: {
        entryFileNames: 'app.js',
        chunkFileNames: 'chunk-[hash].js',
        assetFileNames: (info) => {
          if (info.name && info.name.endsWith('.css')) return 'app.css'
          return '[name]-[hash][extname]'
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/admin/api': 'http://127.0.0.1:3040',
      '/api': 'http://127.0.0.1:3040',
    },
  },
})
