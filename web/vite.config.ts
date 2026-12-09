import { writeFileSync, mkdirSync } from 'node:fs';
import { resolve } from 'node:path';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

const PLACEHOLDER_CONTENT =
  'Placeholder versionado para permitir que `go test` e `go build` compilem em checkout limpo antes de `bun run build` gerar o bundle MPA em `web/dist/`.\n';

function preservePlaceholderPlugin() {
  return {
    name: 'preserve-dist-placeholder',
    closeBundle() {
      const distDir = resolve(__dirname, 'dist');
      mkdirSync(distDir, { recursive: true });
      writeFileSync(resolve(distDir, 'placeholder.txt'), PLACEHOLDER_CONTENT, 'utf8');
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), preservePlaceholderPlugin()],
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/schemas': 'http://127.0.0.1:8080',
      '/ws': {
        target: 'ws://127.0.0.1:8080',
        ws: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: {
      input: {
        board: resolve(__dirname, 'index.html'),
        play: resolve(__dirname, 'play.html'),
        host: resolve(__dirname, 'host.html'),
        about: resolve(__dirname, 'about.html'),
        guide: resolve(__dirname, 'guide.html'),
        create: resolve(__dirname, 'create.html'),
      },
    },
  },
  test: {
    environment: 'happy-dom',
    setupFiles: ['./src/test-setup.ts'],
    globals: true,
  },
});
