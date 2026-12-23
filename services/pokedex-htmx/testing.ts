export type Radio = { name: string; value: number; checked: boolean }

// Match form="turn" because the radios sit outside the form.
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

// Collect the checked radios and hidden fields linked to the turn form.
export function turnFormData(html: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [tag] of html.matchAll(/<input\b[^>]*>/g)) {
    const attrs = new Map([...tag.matchAll(/\s([\w-]+)(?:="([^"]*)")?/g)]
      .map((m) => [m[1], m[2] ?? ''] as const))
    if (attrs.get('form') !== 'turn') continue
    const type = attrs.get('type')
    if (type === 'hidden' || (type === 'radio' && attrs.has('checked'))) {
      out[attrs.get('name') ?? ''] = attrs.get('value') ?? ''
    }
  }
  return out
}
