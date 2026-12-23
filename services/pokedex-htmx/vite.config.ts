// The image runs dist/server.js without node_modules. CI starts this
// bundle and checks /healthz in addition to testing the source.
import { defineConfig } from 'vite'

export default defineConfig({
  // Resolve the linked API client's imports through this service's node_modules.
  // The start script sets --preserve-symlinks for the same reason.
  resolve: {
    preserveSymlinks: true,
  },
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
      // Node supplies its own built-in modules.
      external: [/^node:/],
    },
  },
  ssr: {
    // Bundle package dependencies so the image can run without node_modules.
    noExternal: true,
  },
})
