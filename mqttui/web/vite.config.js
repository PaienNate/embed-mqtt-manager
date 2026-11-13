import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue2';
import legacy from '@vitejs/plugin-legacy';
import { nodePolyfills } from 'vite-plugin-node-polyfills';
import { fileURLToPath, URL } from 'node:url';

// The build is derived from redisui/web (same base, same IE11 strategy):
// relative base so the SPA works under any host prefix, a nomodule ES5 bundle
// for legacy browsers and only the browser globals the code actually needs.
export default defineConfig({
  base: './',
  plugins: [
    vue(),
    legacy({
      targets: ['ie >= 11'],
      additionalLegacyPolyfills: ['regenerator-runtime/runtime'],
      renderLegacyChunks: true,
    }),
    nodePolyfills({
      exclude: ['crypto'],
      protocolImports: false,
      globals: {
        Buffer: true,
        process: true,
        global: true,
        globalThis: true,
      },
    }),
  ],
  resolve: {
    extensions: ['.mjs', '.js', '.mts', '.ts', '.jsx', '.tsx', '.json', '.vue', '.scss'],
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
      assert: fileURLToPath(new URL('./src/shims/assert.js', import.meta.url)),
      'assert/': fileURLToPath(new URL('./src/shims/', import.meta.url)),
      crypto: fileURLToPath(new URL('./src/shims/crypto.js', import.meta.url)),
    },
  },
  define: {
    'process.env': {},
    global: 'globalThis',
  },
  optimizeDeps: {
    include: ['element-ui', 'vue-i18n', 'sockjs-client', 'vue-virtual-scroller', 'codemirror', 'axios'],
  },
  build: {
    outDir: 'dist',
    chunkSizeWarningLimit: 4000,
    // Keep small assets (notably the Element icon fonts) as files: IE11 is
    // unreliable with data-URI web fonts.
    assetsInlineLimit: 0,
  },
});
