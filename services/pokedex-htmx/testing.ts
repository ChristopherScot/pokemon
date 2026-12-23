export type Radio = { name: string; value: number; checked: boolean }

// The radios sit outside the form. Look for form="turn" regardless
// of attribute order and keep the checked state of each input.
export function turnRadios(html: string): Radio[] {
  const out: Radio[] = []
  for (const [tag] of html.matchAll(/<input\b[^>]*>/g)) {
    const attrs = new Map([...tag.matchAll(/\s([\w-]+)(?:="([^"]*)")?/g)]
      .map((m) => [m[1], m[2] ?? ''] as const))
    if (attrs.get('type') !== 'radio' || attrs.get('form') !== 'turn') continue
    out.push({ name: attrs.get('name') ?? '', value: Number(attrs.get('value')), checked: attrs.has('checked') })
  }
  return out
}
