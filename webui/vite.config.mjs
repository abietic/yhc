import {defineConfig} from 'vite';
import tailwind from '@tailwindcss/vite';

export default defineConfig({
  base: './',
  // Escape multiline grammar strings so minified assets retain significant whitespace.
  esbuild: {supported: {'template-literal': false}},
  plugins: [
    {
      name: 'katex-local-woff2',
      enforce: 'pre',
      transform(code, id) {
        if (!id.endsWith('/katex/dist/katex.min.css')) return;
        return code.replace(/,url\(fonts\/[^)]+\.(?:woff|ttf)\) format\("[^"]+"\)/g, '');
      },
    },
    tailwind(),
  ],
  build: {
    target: ['safari16.4', 'chrome111'],
    outDir: '../internal/webui/assets/rich',
    emptyOutDir: true, assetsInlineLimit: 0, modulePreload: false, cssCodeSplit: false,
    license: {fileName: 'THIRD-PARTY.md'},
    rollupOptions: {
      input: 'src/blocks.tsx', preserveEntrySignatures: 'strict',
      output: {
        entryFileNames: 'blocks.mjs', chunkFileNames: '[name].mjs',
        assetFileNames: asset => asset.names.some(name => name.endsWith('.woff2')) ? '[name][extname]' : 'blocks[extname]',
      },
    },
  },
});
