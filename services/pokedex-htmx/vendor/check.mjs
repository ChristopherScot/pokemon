// The server uses the embedded page.js until npm run vendor refreshes it.
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const here = dirname(fileURLToPath(import.meta.url))
const page = readFileSync(join(here, '..', 'client', 'page.js'), 'utf8')
const sources = readFileSync(join(here, 'sources.ts'), 'utf8')

if (!sources.includes(JSON.stringify(page))) {
  console.error('vendor/sources.ts does not match client/page.js - run `npm run vendor`')
  process.exit(1)
}
