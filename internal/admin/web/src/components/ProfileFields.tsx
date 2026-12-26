const emailPattern = /^[^\s@<>]+@[^\s@<>]+$/

export function profileError(displayName: string, email: string): string {
  const length = Array.from(displayName.trim()).length
  if (length < 1 || length > 64) return 'Display name must be 1 to 64 characters'
  if (!emailPattern.test(email.trim())) return 'Enter a valid email address'
  return ''
}

export function ProfileFields({ displayName, email, onDisplayName, onEmail }: {
  displayName: string
  email: string
  onDisplayName: (value: string) => void
  onEmail: (value: string) => void
}) {
  return (
    <>
      <label>
        Display name
        <input name="display_name" autoComplete="name" value={displayName} onChange={(e) => onDisplayName(e.target.value)} required />
      </label>
      <label>
        Email
        <input name="email" type="email" autoComplete="email" maxLength={254} value={email} onChange={(e) => onEmail(e.target.value)} required />
      </label>
    </>
  )
}
