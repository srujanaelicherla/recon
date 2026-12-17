export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

export type User = {
  id: string
  email: string
  display_name: string
  active_workspace_id: string | null
}

export type Session = {
  access_token: string
  refresh_token: string
  expires_in: number
  token_type: string
  user: User
}

export type Workspace = {
  id: string
  name: string
  business_type: string
  base_currency: string
  timezone: string
  fy_start_month: number
  gstin: string | null
  invoice_prefix: string
  payment_instructions: string
  auto_confirm_strict: boolean
  file_retention_days: number
  is_demo: boolean
  data_origin: "user" | "demo"
  role: string
  created_at: string
}

export type Page<T> = {
  data: T[]
  page: { next_cursor: string | null; has_more: boolean }
}

const apiBase = () => import.meta.env.VITE_API_URL || "http://localhost:8080"

export async function request<T>(
  path: string,
  options: {
    method?: string
    body?: unknown
    token?: string | null
    idempotencyKey?: string
  } = {},
): Promise<T> {
  const headers = new Headers()
  if (options.body !== undefined) headers.set("Content-Type", "application/json")
  if (options.token) headers.set("Authorization", `Bearer ${options.token}`)
  if (options.idempotencyKey) headers.set("Idempotency-Key", options.idempotencyKey)
  const response = await fetch(`${apiBase()}${path}`, {
    method: options.method ?? (options.body !== undefined ? "POST" : "GET"),
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  })
  const text = await response.text()
  const payload = text ? JSON.parse(text) as { error?: { code?: string; message?: string } } : null
  if (!response.ok) {
    throw new ApiError(
      response.status,
      payload?.error?.code ?? "request_failed",
      payload?.error?.message ?? "The request failed.",
    )
  }
  return payload as T
}

export function authConfig() {
  return request<{ mode: "hmac" | "supabase" }>("/v1/auth/config")
}
