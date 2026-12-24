import { readFileSync, statSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))

function findAssetDir(): string {
  for (const dir of [join(here, 'assets'), join(here, 'dist', 'assets')]) {
    try {
      readFileSync(join(dir, '.vite', 'manifest.json'))
      return dir
    } catch {
      // try the next location
    }
  }
  throw new Error(
    'no asset manifest - run `npm run build:client` before starting the server',
  )
}

export const ASSET_DIR = findAssetDir()

type Manifest = Record<string, { file: string; isEntry?: boolean; imports?: string[] }>

const MANIFEST = join(ASSET_DIR, '.vite', 'manifest.json')

// `npm run dev` rebuilds the bundle while the server runs. Read the
// manifest again when the file changes.
let loaded: { mtimeMs: number; manifest: Manifest } | null = null

function load(): Manifest {
  try {
    const { mtimeMs } = statSync(MANIFEST)
    if (loaded?.mtimeMs !== mtimeMs) {
      loaded = { mtimeMs, manifest: JSON.parse(readFileSync(MANIFEST, 'utf8')) as Manifest }
    }
  } catch (err) {
    // A rebuild deletes the manifest before it writes the new one.
    // Until then, keep the last manifest that loaded.
    if (!loaded) throw err
  }
  return loaded.manifest
}

export function assetURL(entry: Entry): string {
  return `/assets/${lookup(entry).file}`
}

export type Entry = 'battle' | 'lobby' | 'pokedex'

function lookup(entry: Entry) {
  const hit = load()[`client/${entry}-entry.tsx`]
  if (!hit) throw new Error(`no built bundle for ${entry}`)
  return hit
}

export function preloadURLs(entry: Entry): string[] {
  const m = load()
  const out: string[] = []
  const seen = new Set<string>()

  const walk = (key: string) => {
    if (seen.has(key)) return
    seen.add(key)
    const chunk = m[key]
    if (!chunk) return
    out.push(`/assets/${chunk.file}`)
    for (const next of chunk.imports ?? []) walk(next)
  }
  for (const key of lookup(entry).imports ?? []) walk(key)
  return out
}
