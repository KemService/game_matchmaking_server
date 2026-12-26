export function capacity(current?: number, max?: number) {
  return current == null ? '—' : `${current}/${max ?? '—'}`
}
