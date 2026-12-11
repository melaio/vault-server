import { defineConfig } from 'vitest/config';

// The web vault calls the server on its own origin (no CORS): in dev Vite
// forwards /api to the server in MELAIO_DEV_API (default http://localhost:8080).
export default defineConfig({
  esbuild: { jsx: 'automatic' },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: process.env.MELAIO_DEV_API || 'http://localhost:8080', changeOrigin: true },
    },
  },
  build: { target: 'es2022' },
  test: { environment: 'node', include: ['test/**/*.test.{ts,tsx}'] },
});
