// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { Downloads, pickLinks } from './Downloads.tsx'

afterEach(() => { vi.unstubAllGlobals() })

const mac = { os: 'darwin', arch: 'arm64', label: 'macOS · Apple Silicon' } as const

const release = (tag: string, assets: string[], over = {}) => ({
  tag_name: tag,
  assets: assets.map((name) => ({ name, browser_download_url: `https://x/${name}` })),
  ...over,
})

test('each tool gets its own newest release', () => {
  const links = pickLinks([
    release('v0.1.2', ['pokedex-cli_darwin_arm64.tar.gz']),
    release('v0.1.1', ['pokedex-tui_darwin_arm64.tar.gz', 'pokedex-cli_darwin_arm64.tar.gz']),
  ], mac)

  const byName = Object.fromEntries(links.map((l) => [l.tool.prefix, l.tag]))
  expect(byName['pokedex-cli']).toBe('v0.1.2')
  expect(byName['pokedex-tui']).toBe('v0.1.1')
})

test('drafts and prereleases are skipped', () => {
  const links = pickLinks([
    release('v0.2.0', ['pokedex-cli_darwin_arm64.tar.gz'], { prerelease: true }),
    release('v0.1.9', ['pokedex-cli_darwin_arm64.tar.gz'], { draft: true }),
    release('v0.1.8', ['pokedex-cli_darwin_arm64.tar.gz']),
  ], mac)
  expect(links.find((l) => l.tool.prefix === 'pokedex-cli')?.tag).toBe('v0.1.8')
})

test('a build for another machine is not offered', () => {
  const links = pickLinks([release('v1', ['pokedex-cli_linux_amd64.tar.gz'])], mac)
  expect(links).toHaveLength(0)
})

test('a failed fetch shows nothing at all', async () => {
  vi.stubGlobal('fetch', async () => { throw new Error('offline') })
  const { container } = render(<Downloads />)
  await waitFor(() => expect(container.querySelector('#downloads')).toBeNull())
})

test('an unrecognised platform shows nothing', async () => {
  vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Windows NT 10.0)' })
  vi.stubGlobal('fetch', async () => ({ ok: true, json: async () => [] }))
  const { container } = render(<Downloads />)
  await waitFor(() => expect(container.querySelector('#downloads')).toBeNull())
})

test('a matching build is offered for this machine', async () => {
  vi.stubGlobal('navigator', {
    userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36',
  })
  vi.stubGlobal('fetch', async () => ({
    ok: true,
    json: async () => [release('v0.1.2', [
      'pokedex-cli_darwin_amd64.tar.gz',
      'pokedex-tui_darwin_amd64.tar.gz',
    ])],
  }))

  render(<Downloads />)
  const link = await screen.findByRole('link', { name: /Pokedex CLI/ })
  expect(link).toHaveAttribute('href', 'https://x/pokedex-cli_darwin_amd64.tar.gz')
  expect(screen.getByText(/for macOS/)).toBeTruthy()
  expect(screen.getByRole('link', { name: /other platforms/i })).toBeTruthy()
})

test('a tool released under its own tag shows its version, and the full list is one click away', async () => {
  vi.stubGlobal('navigator', {
    userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36',
  })
  vi.stubGlobal('fetch', async () => ({
    ok: true,
    json: async () => [
      release('pokedex-mobile/v0.3.5', ['pokedex-mobile.apk']),
      release('pokedex-cli/v0.1.3', ['pokedex-cli_darwin_amd64.tar.gz']),
    ],
  }))

  render(<Downloads />)
  const link = await screen.findByRole('link', { name: /Pokedex CLI/ })
  // Anchored: the raw tag "pokedex-cli/v0.1.3" also contains "v0.1.3".
  expect(link).toHaveTextContent(/· v0\.1\.3$/)
  // Latest here would be the mobile release, which has no CLI at all.
  expect(screen.getByRole('link', { name: /other platforms/i }))
    .toHaveAttribute('href', 'https://github.com/ChristopherScot/pokemon/releases')
})
