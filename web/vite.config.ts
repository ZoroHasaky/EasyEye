import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

// 构建产物直接输出到服务端的 embed 目录，由 Go 二进制托管（docs/05 §2.1）。
// public/.keep 会被复制过去，保证 go:embed 在清空目录后仍有占位文件。
export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    outDir: fileURLToPath(new URL('../server/internal/webui/dist', import.meta.url)),
    emptyOutDir: true,
  },
  server: {
    proxy: {
      '/api': { target: 'http://127.0.0.1:8800', ws: true },
    },
  },
  test: {
    environment: 'jsdom',
  },
})
