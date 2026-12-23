import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'node',
    env: {
      POKEDEX_NO_RETRY: '1',
      // Test Secure cookies even if a developer enabled HTTP locally.
      INSECURE_COOKIES: '',
    },
    testTimeout: 30_000,
    setupFiles: ['./vitest.setup.ts'],
    include: ['**/*.test.ts', '**/*.test.tsx'],
    exclude: ['node_modules/**', 'dist/**'],
  },
})
