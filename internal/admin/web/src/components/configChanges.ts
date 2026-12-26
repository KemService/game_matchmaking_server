// PATCH replaces complete top-level values. Omitted fields stay unchanged.
export function configChanges(original: Record<string, unknown>, text: string): Record<string, unknown> | string {
  const invalid = 'Configuration must be a valid JSON object.'
  let next: unknown
  try {
    next = JSON.parse(text)
  } catch {
    return invalid
  }
  if (!next || Array.isArray(next) || typeof next !== 'object') return invalid
  if (Object.keys(original).some((key) => !Object.hasOwn(next, key))) {
    return 'PATCH cannot remove top-level keys. Keep the existing keys.'
  }
  const changes = Object.fromEntries(Object.entries(next).filter(([key, value]) =>
    JSON.stringify(value) !== JSON.stringify(original[key])))
  return Object.keys(changes).length ? changes : 'There are no changes to save.'
}
