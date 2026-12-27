import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'node',
    coverage: {
      enabled: Boolean(process.env.POKEDEX_COVERAGE_DIR),
      provider: 'v8',
      clean: false,
      reportsDirectory: process.env.POKEDEX_COVERAGE_DIR,
      reporter: ['json-summary'],
      include: ['*.ts', 'client/**/*.{ts,tsx}'],
      exclude: ['**/*.test.{ts,tsx}', 'vite*.config.ts', 'vitest.setup.ts'],
    },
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
