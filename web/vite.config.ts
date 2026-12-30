import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { loadEnv } from 'vite';
import { VitePWA } from 'vite-plugin-pwa';
import { defineConfig } from 'vitest/config';

// The server's address, from the same .env the server reads.
const { ADDR = '127.0.0.1:8080' } = loadEnv('', '..', 'ADDR');

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    VitePWA({
      strategies: 'injectManifest',
      srcDir: 'src',
      filename: 'sw.ts',
      // updates.ts does that, and not on the page that is printed.
      injectRegister: false,
      injectManifest: { rollupFormat: 'iife', globPatterns: ['**/*.{html,js,css,woff2,svg,png}'], globIgnores: ['{fix,approve}.html', 'assets/{fix,approve}-*'] },
      manifest: {
        id: '/',
        name: 'Audits',
        short_name: 'Audits',
        lang: 'en-GB',
        start_url: '/',
        scope: '/',
        display: 'standalone',
        theme_color: '#FFFFFF',
        background_color: '#F6F7F8',
        icons: [
          { src: '/icon-192.png', sizes: '192x192', type: 'image/png' },
          { src: '/icon-512.png', sizes: '512x512', type: 'image/png' },
          { src: '/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
      },
    }),
  ],
  // The build of Dexie for browsers of today, a little smaller than the one it gives by itself.
  resolve: { alias: [{ find: /^dexie$/, replacement: 'dexie/dist/modern/dexie.mjs' }] },
  build: {
    // The content policy lets fonts come from files only, not from data inside the style sheet.
    assetsInlineLimit: 0,
    // The app, and the pages of links in emails, which load nothing of the rest.
    rolldownOptions: { input: ['index.html', 'fix.html', 'approve.html'] },
  },
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    proxy: { '/api': `http://${ADDR}` },
  },
  test: { include: ['src/**/*.test.{ts,tsx}'] },
});
