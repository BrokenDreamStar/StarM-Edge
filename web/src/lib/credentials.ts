// 管理员凭据规则：账号 3–18 位、密码 6–18 位，均只允许字母、数字与 ASCII 标点。
export const ADMIN_USERNAME_MIN = 3
export const ADMIN_USERNAME_MAX = 18
export const ADMIN_PASSWORD_MIN = 6
export const ADMIN_PASSWORD_MAX = 18

// ASCII 标点四段：!-/、:-@、[-`、{-~。
const CREDENTIAL_CHAR = /[A-Za-z0-9!-/:-@[-\x60{-~]/
// 账号只允许字母、数字与 . _ -。
const USERNAME_CHAR = /[A-Za-z0-9._-]/

export function hasOnlyCredentialChars(value: string): boolean {
  return [...value].every((char) => CREDENTIAL_CHAR.test(char))
}

export function isValidAdminUsername(value: string): boolean {
  const name = value.trim()
  if (name.length < ADMIN_USERNAME_MIN || name.length > ADMIN_USERNAME_MAX) return false
  if (![...name].every((char) => USERNAME_CHAR.test(char))) return false
  return /^[A-Za-z0-9]/.test(name) && /[A-Za-z0-9]$/.test(name)
}

export function isValidAdminPassword(value: string): boolean {
  return (
    value.length >= ADMIN_PASSWORD_MIN &&
    value.length <= ADMIN_PASSWORD_MAX &&
    hasOnlyCredentialChars(value)
  )
}
