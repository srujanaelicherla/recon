const safeLimit = Number.MAX_SAFE_INTEGER

export function parseScaled(input: string, scale: number): number | null {
  const trimmed = input.trim()
  if (!/^\d+(\.\d+)?$/.test(trimmed)) return null
  const [whole, fraction = ""] = trimmed.split(".")
  if (fraction.length > scale) return null
  const digits = whole + fraction.padEnd(scale, "0")
  if (digits.length > 15) return null
  const value = Number(digits)
  if (!Number.isSafeInteger(value)) return null
  return value
}

export function formatScaled(value: number, scale: number): string {
  const negative = value < 0
  const abs = Math.abs(value)
  const factor = 10 ** scale
  const whole = Math.floor(abs / factor)
  const fraction = String(abs % factor).padStart(scale, "0").replace(/0+$/, "")
  const text = fraction ? `${whole}.${fraction}` : String(whole)
  return negative ? `-${text}` : text
}

export function formatMoney(minor: number, currency = "INR"): string {
  const negative = minor < 0
  const abs = Math.abs(minor)
  const whole = Math.floor(abs / 100).toLocaleString("en-IN")
  const fraction = String(abs % 100).padStart(2, "0")
  const amount = `${whole}.${fraction}`
  const prefix = currency === "INR" ? "₹" : `${currency} `
  return `${negative ? "-" : ""}${prefix}${amount}`
}

export function lineTotal(quantityMicros: number, unitMinor: number, discountMinor: number, taxRateBps: number): number | null {
  const extension = divRound(quantityMicros * unitMinor, 1_000_000)
  const tax = divRound(extension * taxRateBps, 10_000)
  if (!Number.isSafeInteger(extension) || !Number.isSafeInteger(tax)) return null
  const total = extension + tax - discountMinor
  if (total < 1 || total > safeLimit) return null
  return total
}

function divRound(numerator: number, denominator: number): number {
  const q = Math.floor(numerator / denominator)
  const r = numerator % denominator
  return r * 2 >= denominator ? q + 1 : q
}

export function idempotencyKey(scope: string): string {
  const existing = sessionStorage.getItem(scope)
  if (existing) return existing
  const created = crypto.randomUUID()
  sessionStorage.setItem(scope, created)
  return created
}
