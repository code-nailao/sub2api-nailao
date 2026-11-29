// Local preview only; not committed. Serves the Portal webapp against a mock plaza
// and the Portal browser fixture (both loopback).
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  server: {
    host: '127.0.0.1',
    port: 5191,
    strictPort: true,
    proxy: {
      '/api/v1': 'http://127.0.0.1:18097',
      '/api/home': 'http://127.0.0.1:18095',
      '/public': 'http://127.0.0.1:18095',
      '/home-assets': 'http://127.0.0.1:18095'
    }
  }
})
