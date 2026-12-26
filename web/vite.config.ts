import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  base: '/kino/',
  plugins: [react()],
  worker: {
    format: 'es',
  },
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    proxy: {
      '/kino/api': {
        target: 'http://127.0.0.1:18091',
        changeOrigin: false,
      },
      '/kino/ext': {
        target: 'http://127.0.0.1:18091',
        changeOrigin: false,
      },
      '/kino/healthz': {
        target: 'http://127.0.0.1:18091',
        changeOrigin: false,
      },
    },
  },
});
