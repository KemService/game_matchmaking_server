import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Dev server ngoài Docker proxy /api sang admin-api.
// Có thể đổi đích bằng biến môi trường ADMIN_API_PROXY_TARGET.
export default defineConfig(() => {
  const env = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env
  const apiTarget = env?.ADMIN_API_PROXY_TARGET || 'http://127.0.0.1:8082'
  return {
    plugins: [react()],
    server: {
      proxy: {
        '/api': {
          target: apiTarget,
          changeOrigin: true,
        },
      },
    },
  }
})
