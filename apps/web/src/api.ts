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

export type Customer = {
  id: string
  display_name: string
  email: string | null
  currency: string
  payment_terms_days: number
  outstanding_minor: number
  archived: boolean
}

export type InvoiceLine = {
  id: string
  description: string
  quantity_micros: number
  unit_amount_minor: number
  discount_minor: number
  tax_rate_bps: number
  tax_minor: number
  line_total_minor: number
}

export type Invoice = {
  id: string
  customer_id: string
  number: string | null
  status: string
  derived_state: string
  currency: string
  issue_date: string | null
  due_date: string | null
  subtotal_minor: number
  discount_minor: number
  tax_minor: number
  total_minor: number
  allocated_minor: number
  credited_minor: number
  outstanding_minor: number
  data_origin: string
  payment_instructions: string
  lines: InvoiceLine[]
}

export type PublicInvoice = {
  business_name: string
  customer_name: string
  number: string
  status: string
  currency: string
  total_minor: number
  outstanding_minor: number
  due_date: string | null
  payment_instructions: string
  lines: InvoiceLine[]
  data_origin: string
}

export type Page<T> = {
  data: T[]
  page: { next_cursor: string | null; has_more: boolean }
}

const apiBase = () => import.meta.env.VITE_API_URL || "http://localhost:8080"

type Call = {
  method?: string
  body?: unknown
  token?: string | null
  idempotencyKey?: string
  skipAuthRetry?: boolean
}

let sessionRefresher: (() => Promise<string | null>) | null = null
let refreshInFlight: Promise<string | null> | null = null

export function setSessionRefresher(fn: (() => Promise<string | null>) | null) {
  sessionRefresher = fn
}

export function refreshAccessToken() {
  if (!sessionRefresher) return Promise.resolve(null)
  if (!refreshInFlight) {
    refreshInFlight = sessionRefresher().finally(() => {
      refreshInFlight = null
    })
  }
  return refreshInFlight
}

async function fetchOnce(path: string, options: Call, token: string | null | undefined) {
  const headers = new Headers()
  if (options.body !== undefined) headers.set("Content-Type", "application/json")
  if (token) headers.set("Authorization", `Bearer ${token}`)
  if (options.idempotencyKey) headers.set("Idempotency-Key", options.idempotencyKey)
  return fetch(`${apiBase()}${path}`, {
    method: options.method ?? (options.body !== undefined ? "POST" : "GET"),
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  })
}

async function fetchAuthed(path: string, options: Call) {
  const response = await fetchOnce(path, options, options.token)
  if (response.status !== 401 || !options.token || options.skipAuthRetry) return response
  const next = await refreshAccessToken()
  if (!next || next === options.token) return response
  return fetchOnce(path, options, next)
}

function errorFrom(status: number, payload: { error?: { code?: string; message?: string } } | null) {
  return new ApiError(status, payload?.error?.code ?? "request_failed", payload?.error?.message ?? "The request failed.")
}

export async function request<T>(path: string, options: Call = {}): Promise<T> {
  const response = await fetchAuthed(path, options)
  const text = await response.text()
  const payload = text ? JSON.parse(text) as { error?: { code?: string; message?: string } } : null
  if (!response.ok) throw errorFrom(response.status, payload)
  return payload as T
}

export type Overview = {
  currency: string
  from?: string
  to?: string
  data_origin: string
  invoiced_minor: number
  outstanding_minor: number
  overdue_minor: number
  cash_in_minor: number
  unallocated_minor: number
  cash_out_minor: number
  reconciliation_rate_bps: number
  aging: { bucket: string; amount_minor: number }[]
}

export async function download(path: string, token: string, body: unknown): Promise<Blob> {
  const response = await fetchAuthed(path, { method: "POST", token, body })
  if (!response.ok) {
    const text = await response.text()
    const payload = text ? JSON.parse(text) as { error?: { code?: string; message?: string } } : null
    throw errorFrom(response.status, payload)
  }
  return response.blob()
}

export type SourceAccount = {
  id: string
  display_name: string
  kind: string
  currency: string
}

export type ImportBatch = {
  id: string
  source_account_id: string
  status: string
  original_filename: string
  rows?: ImportRow[]
  job_id?: string
}

export type ImportRow = {
  id: string
  row_number: number
  status: string
  duplicate_class: string
  parsed: { posted_on?: string; description?: string; direction?: string; amount_minor?: number; reference?: string }
  errors?: string[]
}

export type BankTransaction = {
  id: string
  posted_on: string
  description: string
  reference: string | null
  direction: string
  amount_minor: number
  currency: string
  allocated_minor: number
  unallocated_minor: number
  status: string
}

export type Suggestion = {
  id: string
  transaction_id: string
  score: number
  action: string
  status: string
  evidence: { reason?: string; kind?: string }
  candidates: { invoice_id: string; invoice_number: string; proposed_amount_minor: number }[]
}

export async function upload<T>(path: string, file: File, fields: Record<string, string>, token: string | null): Promise<T> {
  const body = new FormData()
  body.set("file", file)
  for (const [key, value] of Object.entries(fields)) body.set(key, value)
  const headers = new Headers()
  if (token) headers.set("Authorization", `Bearer ${token}`)
  const response = await fetch(`${apiBase()}${path}`, { method: "POST", headers, body })
  const text = await response.text()
  const payload = text ? JSON.parse(text) as { error?: { code?: string; message?: string } } : null
  if (!response.ok) {
    throw new ApiError(response.status, payload?.error?.code ?? "request_failed", payload?.error?.message ?? "The request failed.")
  }
  return payload as T
}

export function authConfig() {
  return request<{ mode: "hmac" | "supabase" }>("/v1/auth/config")
}
