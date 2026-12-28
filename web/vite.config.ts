import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

// The browser uses one origin; Vite forwards API calls to the Go server.
const proxy = { '/v1': process.env.API_URL ?? 'http://127.0.0.1:8080' };

export default defineConfig({
  plugins: [react()],
  server: { host: '127.0.0.1', port: 5173, strictPort: true, proxy },
  preview: { host: '127.0.0.1', port: 5173, strictPort: true, proxy },
  // Mostly the LiveKit client, which every meeting page needs.
  build: { chunkSizeWarningLimit: 1000 },
  test: { include: ['src/**/*.test.{ts,tsx}'], environment: 'jsdom', restoreMocks: true },
});
