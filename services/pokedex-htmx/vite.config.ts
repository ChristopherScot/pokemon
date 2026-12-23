// The image runs dist/server.js without node_modules. CI starts this
// bundle and checks /healthz in addition to testing the source.
import { defineConfig } from 'vite'

export default defineConfig({
  build: {
    ssr: true,
    target: 'node22',
    outDir: 'dist',
    sourcemap: false,
    rollupOptions: {
      input: 'server.ts',
      output: {
        format: 'esm',
        entryFileNames: 'server.js',
        inlineDynamicImports: true,
      },
      external: [/^node:/],
    },
  },
  ssr: {
    noExternal: true,
  },
})
