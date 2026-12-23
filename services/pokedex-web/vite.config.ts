import { defineConfig } from 'vite'

export default defineConfig({
  // Resolve the linked API client's imports through this service's node_modules.
  resolve: {
    preserveSymlinks: true,
  },
  build: {
    ssr: true,
    target: 'node22',
    outDir: 'dist',
    emptyOutDir: false,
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
    noExternal: true,
  },
})
