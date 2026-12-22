// PATCH replaces complete top-level values. Omitted fields stay unchanged.
export function configChanges(original: Record<string, unknown>, text: string): Record<string, unknown> | string {
  const invalid = 'Cấu hình phải là một đối tượng JSON hợp lệ.'
  let next: unknown
  try {
    next = JSON.parse(text)
  } catch {
    return invalid
  }
  if (!next || Array.isArray(next) || typeof next !== 'object') return invalid
  if (Object.keys(original).some((key) => !Object.hasOwn(next, key))) {
    return 'Không thể xóa khóa cấp cao bằng PATCH. Hãy giữ lại các khóa hiện có.'
  }
  const changes = Object.fromEntries(Object.entries(next).filter(([key, value]) =>
    JSON.stringify(value) !== JSON.stringify(original[key])))
  return Object.keys(changes).length ? changes : 'Chưa có thay đổi để lưu.'
}
