import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8340',
        changeOrigin: true,
      },
    },
  },
  build: {
    rollupOptions: {
      output: {
        manualChunks: {
          'vendor-react': ['react', 'react-dom', 'react-router-dom'],
          // 登录和控制台共用的基础表单单独缓存，其余控件与图表跟随业务页按需下载。
          'vendor-arco': ['@arco-design/web-react/es/Form', '@arco-design/web-react/es/Input'],
          // 核心绘图库独立缓存。依赖图仍由任务页动态加载，登录和普通列表不请求它。
          'vendor-echarts': ['echarts/core'],
        },
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: './src/test/setup.ts',
    globals: true,
    include: ['src/**/*.test.ts', 'src/**/*.test.tsx'],
  },
})
