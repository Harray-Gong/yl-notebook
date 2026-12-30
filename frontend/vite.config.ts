import {defineConfig} from 'vite'
import vue from '@vitejs/plugin-vue'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [vue()],
  build: { assetsInlineLimit: 0 }, // 安全策略不允许内嵌字体
})
