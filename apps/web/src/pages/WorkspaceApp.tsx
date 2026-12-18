import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Link, Navigate, Route, Routes } from "react-router-dom"
import { download, request, type Invoice, type Overview as OverviewReport, type Page, type Session, type Workspace } from "../api"
import { useAuth } from "../auth"
import { formatMoney } from "../money"
import { HoldConfirm, OriginMenu, PillNav, ProgressButton, SearchExpand, SkeletonHandoff, SquashToggle } from "../motion"
import { Customers } from "./Customers"
import { ImportsPage } from "./Imports"
import { InvoiceDetail, InvoiceEditor, InvoiceList } from "./Invoices"
import { ReconcilePage } from "./Reconcile"
import { TransactionsPage } from "./Transactions"
const timezones = ["Asia/Kolkata", "Asia/Dubai", "Europe/London", "America/New_York", "America/Los_Angeles", "UTC"]
const currencies = ["INR", "USD", "EUR", "GBP"]

export function WorkspaceApp() {
  const auth = useAuth()
  const [workspaces, setWorkspaces] = useState<Workspace[] | null>(null)
  const [error, setError] = useState("")

  async function load() {
    if (!auth.accessToken) return
    const page = await request<Page<Workspace>>("/v1/workspaces", { token: auth.accessToken })
    setWorkspaces(page.data)
  }

  useEffect(() => {
    if (!auth.accessToken) return
    let cancelled = false
    request<Page<Workspace>>("/v1/workspaces", { token: auth.accessToken })
      .then((page) => { if (!cancelled) setWorkspaces(page.data) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load workspaces.") })
    return () => { cancelled = true }
  }, [auth.accessToken])

  if (auth.loading || workspaces === null && !error) {
    return <main className="stage"><SkeletonHandoff ready={false} lines={6}><span /></SkeletonHandoff></main>
  }
  if (error) return <main className="p-8"><p role="alert">{error}</p></main>
  if (!workspaces || workspaces.length === 0) return <Onboarding onCreated={load} />

  const active = workspaces.find((item) => item.id === auth.user?.active_workspace_id) ?? workspaces[0]
  return (
    <Shell workspaces={workspaces} active={active} onSwitch={async (id) => {
      await request("/v1/me/active-workspace", { method: "PUT", token: auth.accessToken, body: { workspace_id: id } })
      await auth.refreshUser()
      await load()
    }}>
      <Routes>
        <Route index element={<Overview workspace={active} />} />
        <Route path="customers" element={<Customers workspaceId={active.id} currency={active.base_currency} role={active.role} />} />
        <Route path="invoices" element={<InvoiceList workspaceId={active.id} currency={active.base_currency} role={active.role} />} />
        <Route path="invoices/new" element={<InvoiceEditor workspaceId={active.id} currency={active.base_currency} role={active.role} />} />
        <Route path="invoices/:invoiceId" element={<InvoiceDetail workspaceId={active.id} currency={active.base_currency} role={active.role} />} />
        <Route path="transactions" element={<TransactionsPage workspaceId={active.id} />} />
        <Route path="imports" element={<ImportsPage workspaceId={active.id} currency={active.base_currency} role={active.role} />} />
        <Route path="reconcile" element={<ReconcilePage workspaceId={active.id} currency={active.base_currency} role={active.role} />} />
        <Route path="reports" element={<Reports workspace={active} />} />
        <Route path="settings" element={<WorkspaceSettings workspace={active} onSaved={load} />} />
        <Route path="account" element={<AccountSettings />} />
        <Route path="new" element={<Onboarding onCreated={load} embedded />} />
        <Route path="*" element={<Navigate to="/app" replace />} />
      </Routes>
    </Shell>
  )
}

const navItems = [
  { to: "/app", label: "Overview", end: true },
  { to: "/app/customers", label: "Customers" },
  { to: "/app/invoices", label: "Invoices" },
  { to: "/app/transactions", label: "Transactions" },
  { to: "/app/imports", label: "Imports" },
  { to: "/app/reconcile", label: "Reconcile" },
  { to: "/app/reports", label: "Reports" },
  { to: "/app/settings", label: "Business settings" },
  { to: "/app/account", label: "Account" },
]

function Shell({ workspaces, active, onSwitch, children }: {
  workspaces: Workspace[]
  active: Workspace
  onSwitch: (id: string) => Promise<void>
  children: ReactNode
}) {
  const auth = useAuth()
  const [query, setQuery] = useState("")
  const visible = navItems.filter((item) => item.label.toLowerCase().includes(query.trim().toLowerCase()))
  return (
    <div className="app-frame">
      <header className="topbar">
        <Link to="/app" className="topbar-brand">
          <span className="topbar-mark" aria-hidden="true">R</span>
          Recon
        </Link>
        <OriginMenu
          label="Workspace"
          value={active.id}
          options={workspaces.map((item) => ({ id: item.id, label: item.name }))}
          onChange={(id) => void onSwitch(id)}
        />
        <div className="topbar-spacer" />
        <SearchExpand value={query} onChange={setQuery} placeholder="Find a section" />
        <Link to="/app/account" className="topbar-user">{auth.user?.display_name || "Account"}</Link>
      </header>
      <div className="shell">
        <aside className="rail">
          <Link to="/app/new" className="block px-1 text-sm text-muted underline">New workspace</Link>
          <PillNav items={visible} />
        </aside>
        <div className="stage">{children}</div>
      </div>
    </div>
  )
}

const agingLabels: Record<string, string> = {
  current: "Current",
  "1_30": "1–30 days",
  "31_60": "31–60 days",
  "61_90": "61–90 days",
  over_90: "Over 90 days",
}

function Overview({ workspace, allowExport = false }: { workspace: Workspace; allowExport?: boolean }) {
  const auth = useAuth()
  const [report, setReport] = useState<OverviewReport | null>(null)
  const [invoices, setInvoices] = useState<Invoice[]>([])
  const [error, setError] = useState("")
  const [from, setFrom] = useState("")
  const [to, setTo] = useState("")
  const [question, setQuestion] = useState("")
  const [answer, setAnswer] = useState("")
  const [asking, setAsking] = useState(false)
  const [exporting, setExporting] = useState("")

  useEffect(() => {
    let cancelled = false
    const query = new URLSearchParams()
    if (from) query.set("from", from)
    if (to) query.set("to", to)
    const suffix = query.toString() ? `?${query.toString()}` : ""
    Promise.all([
      request<OverviewReport>(`/v1/workspaces/${workspace.id}/reports/overview${suffix}`, { token: auth.accessToken }),
      request<Page<Invoice>>(`/v1/workspaces/${workspace.id}/invoices`, { token: auth.accessToken }),
    ]).then(([overview, page]) => {
      if (cancelled) return
      setReport(overview)
      setInvoices(page.data.filter((invoice) => invoice.status === "issued"))
    }).catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load the overview.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspace.id, from, to])

  async function exportReport(format: "csv" | "xlsx") {
    setError("")
    setExporting(format)
    try {
      const blob = await download(`/v1/workspaces/${workspace.id}/reports/exports`, auth.accessToken ?? "", { format })
      const url = URL.createObjectURL(blob)
      const link = document.createElement("a")
      link.href = url
      link.download = format === "csv" ? "reconciliation.csv" : "reconciliation.xlsx"
      link.click()
      URL.revokeObjectURL(url)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not export the report.")
    } finally {
      setExporting("")
    }
  }

  async function ask(event: FormEvent) {
    event.preventDefault()
    setError("")
    setAnswer("")
    setAsking(true)
    try {
      const reply = await request<{ answer: string }>(`/v1/workspaces/${workspace.id}/assistant`, {
        method: "POST",
        token: auth.accessToken,
        body: { question },
      })
      setAnswer(reply.answer)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not answer that question.")
    } finally {
      setAsking(false)
    }
  }

  const empty = report !== null && report.invoiced_minor === 0 && report.cash_in_minor === 0

  return (
    <main className="page">
      <header className="page-head">
        <div>
          <p className="text-sm text-muted">{workspace.role} · {workspace.base_currency} · {workspace.timezone}</p>
          <h1 className="mt-1">{workspace.name}</h1>
        </div>
        <div className="flex flex-wrap gap-3">
          <label className="field"><span>From</span><input type="date" value={from} onChange={(event) => setFrom(event.target.value)} /></label>
          <label className="field"><span>To</span><input type="date" value={to} onChange={(event) => setTo(event.target.value)} /></label>
        </div>
      </header>
      {error ? <p role="alert" className="mt-4">{error}</p> : null}
      <SkeletonHandoff ready={report !== null || error !== ""} lines={4}>
        {empty ? (
          <p className="panel mt-4 leading-relaxed text-muted">
            No invoices or payments in this range. <Link className="underline" to="/app/invoices/new">Create an invoice</Link> or <Link className="underline" to="/app/imports">import a statement</Link>.
          </p>
        ) : null}
        {report && !empty ? (
          <>
            <section className="stat-grid">
              <p className="stat"><span>Outstanding</span><strong>{formatMoney(report.outstanding_minor, report.currency)}</strong></p>
              <p className="stat"><span>Invoiced</span><strong>{formatMoney(report.invoiced_minor, report.currency)}</strong></p>
              <p className="stat"><span>Cash in</span><strong>{formatMoney(report.cash_in_minor, report.currency)}</strong></p>
              <p className="stat"><span>Unallocated</span><strong>{formatMoney(report.unallocated_minor, report.currency)}</strong></p>
            </section>
            <div className="split">
              <section className="panel">
                <h2>Aging</h2>
                <p className="mt-1 text-sm text-muted">Overdue {formatMoney(report.overdue_minor, report.currency)} · cash out {formatMoney(report.cash_out_minor, report.currency)} · reconciled {(report.reconciliation_rate_bps / 100).toFixed(2)}%.</p>
                <ul className="mt-4 grid gap-2 text-sm">
                  {(report.aging ?? []).map((bucket) => (
                    <li key={bucket.bucket} className="flex justify-between gap-4">
                      <span>{agingLabels[bucket.bucket] ?? bucket.bucket}</span>
                      <span>{formatMoney(bucket.amount_minor, report.currency)}</span>
                    </li>
                  ))}
                </ul>
              </section>
              <section className="panel">
                <h2>Open invoices</h2>
                <ul className="mt-4 grid gap-2 text-sm">
                  {invoices.slice(0, 5).map((invoice) => (
                    <li key={invoice.id} className="flex justify-between gap-4">
                      <Link to={`/app/invoices/${invoice.id}`} className="underline">{invoice.number}</Link>
                      <span>{formatMoney(invoice.outstanding_minor, invoice.currency)}</span>
                    </li>
                  ))}
                </ul>
                <form className="mt-4 grid gap-3" onSubmit={ask}>
                  <label className="field"><span>Ask about these figures</span><input value={question} onChange={(event) => setQuestion(event.target.value)} placeholder="How much is still outstanding?" /></label>
                  <ProgressButton className="btn btn-secondary w-fit" pending={asking} type="submit">{asking ? "Asking" : "Ask"}</ProgressButton>
                  {answer ? <p className="text-sm leading-relaxed">{answer}</p> : null}
                </form>
              </section>
            </div>
          </>
        ) : null}
      </SkeletonHandoff>
      {allowExport ? (
        <div className="mt-4 flex flex-wrap gap-3">
          <ProgressButton className="btn btn-secondary" pending={exporting === "csv"} type="button" onClick={() => void exportReport("csv")}>Export CSV</ProgressButton>
          <ProgressButton className="btn btn-secondary" pending={exporting === "xlsx"} type="button" onClick={() => void exportReport("xlsx")}>Export XLSX</ProgressButton>
        </div>
      ) : null}
      <p className="mt-4 text-sm text-muted">Automatic match posting is {workspace.auto_confirm_strict ? "on" : "off"}. These are {workspace.base_currency} rows only.</p>
    </main>
  )
}

function Reports({ workspace }: { workspace: Workspace }) {
  return <Overview workspace={workspace} allowExport />
}

function BusinessTypeField({ value, onChange, disabled = false }: { value: string; onChange: (value: string) => void; disabled?: boolean }) {
  return (
    <label className="field"><span>Business type</span>
      <select disabled={disabled} value={value} onChange={(event) => onChange(event.target.value)}>
        {["freelancer", "agency", "startup", "other"].includes(value) ? null : <option value={value}>{value}</option>}
        <option value="freelancer">Freelancer</option>
        <option value="agency">Agency</option>
        <option value="startup">Startup</option>
        <option value="other">Other</option>
      </select>
    </label>
  )
}

function Onboarding({ onCreated, embedded = false }: { onCreated: () => Promise<void>; embedded?: boolean }) {
  const auth = useAuth()
  const [name, setName] = useState("")
  const [businessType, setBusinessType] = useState("freelancer")
  const [timezone, setTimezone] = useState("Asia/Kolkata")
  const [currency, setCurrency] = useState("INR")
  const [message, setMessage] = useState("")
  const [pending, setPending] = useState(false)

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setPending(true)
    setMessage("")
    try {
      await request("/v1/workspaces", {
        token: auth.accessToken,
        body: { name, business_type: businessType, timezone, base_currency: currency },
      })
      await auth.refreshUser()
      await onCreated()
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not create the workspace.")
    } finally {
      setPending(false)
    }
  }

  return (
    <main className={embedded ? "" : "mx-auto max-w-lg px-6 py-16"}>
      <h1 className="text-4xl">{embedded ? "New workspace" : "Create your workspace"}</h1>
      <p className="mt-3 mb-8 text-muted">Defaults suit an Indian business. You can change the currency and time zone, then skip straight to the overview. Invoice and import steps are optional. Totals are never added across currencies.</p>
      <form className="grid gap-4" onSubmit={onSubmit}>
        <label className="field"><span>Business name</span><input required value={name} onChange={(e) => setName(e.target.value)} /></label>
        <BusinessTypeField value={businessType} onChange={setBusinessType} />
        <label className="field"><span>Time zone</span>
          <select value={timezone} onChange={(e) => setTimezone(e.target.value)}>
            {timezones.map((zone) => <option key={zone}>{zone}</option>)}
          </select>
        </label>
        <label className="field"><span>Currency</span>
          <select value={currency} onChange={(e) => setCurrency(e.target.value)}>
            {currencies.map((code) => <option key={code}>{code}</option>)}
          </select>
        </label>
        {message ? <p role="alert" className="text-sm text-danger">{message}</p> : null}
        <ProgressButton className="btn btn-primary" pending={pending} type="submit">{pending ? "Saving" : "Create workspace"}</ProgressButton>
      </form>
      <button className="btn btn-secondary mt-4" type="button" disabled={pending} onClick={() => void openDemo()}>Open demonstration books</button>
    </main>
  )

  async function openDemo() {
    setPending(true)
    setMessage("")
    try {
      await request("/v1/workspaces/demo", { token: auth.accessToken, body: {} })
      await auth.refreshUser()
      await onCreated()
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not open the demonstration books.")
    } finally {
      setPending(false)
    }
  }
}

function WorkspaceSettings({ workspace, onSaved }: { workspace: Workspace; onSaved: () => Promise<void> }) {
  const auth = useAuth()
  const canEdit = workspace.role === "owner" || workspace.role === "administrator"
  const [form, setForm] = useState({
    name: workspace.name,
    business_type: workspace.business_type,
    timezone: workspace.timezone,
    base_currency: workspace.base_currency,
    fy_start_month: workspace.fy_start_month,
    gstin: workspace.gstin ?? "",
    invoice_prefix: workspace.invoice_prefix,
    payment_instructions: workspace.payment_instructions,
    auto_confirm_strict: workspace.auto_confirm_strict,
    file_retention_days: workspace.file_retention_days,
  })
  const [message, setMessage] = useState("")
  const [pending, setPending] = useState(false)

  useEffect(() => {
    setForm({
      name: workspace.name,
      business_type: workspace.business_type,
      timezone: workspace.timezone,
      base_currency: workspace.base_currency,
      fy_start_month: workspace.fy_start_month,
      gstin: workspace.gstin ?? "",
      invoice_prefix: workspace.invoice_prefix,
      payment_instructions: workspace.payment_instructions,
      auto_confirm_strict: workspace.auto_confirm_strict,
      file_retention_days: workspace.file_retention_days,
    })
  }, [workspace])

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setPending(true)
    setMessage("")
    try {
      await request(`/v1/workspaces/${workspace.id}`, { method: "PATCH", token: auth.accessToken, body: form })
      await onSaved()
      setMessage("Saved.")
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not save settings.")
    } finally {
      setPending(false)
    }
  }

  return (
    <main className="max-w-xl">
      <h1 className="text-4xl">Business settings</h1>
      {!canEdit ? <p className="mt-3 text-sm text-muted">Your role can view these settings. An owner or administrator can change them.</p> : null}
      <form className="mt-8 grid gap-4" onSubmit={onSubmit}>
        <label className="field"><span>Business name</span><input disabled={!canEdit} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></label>
        <BusinessTypeField disabled={!canEdit} value={form.business_type} onChange={(value) => setForm({ ...form, business_type: value })} />
        <label className="field"><span>Time zone</span>
          <select disabled={!canEdit} value={form.timezone} onChange={(e) => setForm({ ...form, timezone: e.target.value })}>
            {timezones.includes(form.timezone) ? null : <option value={form.timezone}>{form.timezone}</option>}
            {timezones.map((zone) => <option key={zone}>{zone}</option>)}
          </select>
        </label>
        <label className="field"><span>Currency</span>
          <select disabled={!canEdit} value={form.base_currency} onChange={(e) => setForm({ ...form, base_currency: e.target.value })}>
            {currencies.includes(form.base_currency) ? null : <option>{form.base_currency}</option>}
            {currencies.map((code) => <option key={code}>{code}</option>)}
          </select>
        </label>
        <label className="field"><span>Financial year starts</span>
          <input disabled={!canEdit} type="number" min={1} max={12} value={form.fy_start_month} onChange={(e) => setForm({ ...form, fy_start_month: Number(e.target.value) })} />
        </label>
        <label className="field"><span>GSTIN, optional</span><input disabled={!canEdit} value={form.gstin} onChange={(e) => setForm({ ...form, gstin: e.target.value })} /></label>
        <label className="field"><span>Invoice prefix</span><input disabled={!canEdit} value={form.invoice_prefix} onChange={(e) => setForm({ ...form, invoice_prefix: e.target.value })} /></label>
        <label className="field"><span>Keep imported files for (days)</span>
          <input disabled={!canEdit} type="number" min={1} max={365} value={form.file_retention_days} onChange={(e) => setForm({ ...form, file_retention_days: Number(e.target.value) })} />
        </label>
        <label className="field"><span>Payment instructions</span><textarea disabled={!canEdit} value={form.payment_instructions} onChange={(e) => setForm({ ...form, payment_instructions: e.target.value })} /></label>
        <div className="flex items-center justify-between gap-4 rounded-2xl border border-line px-4 py-3">
          <span className="text-sm">Automatically post strict matches when reconciliation exists</span>
          <SquashToggle
            checked={form.auto_confirm_strict}
            disabled={!canEdit}
            label="Automatically post strict matches"
            onChange={(next) => setForm({ ...form, auto_confirm_strict: next })}
          />
        </div>
        {message ? <p role="status" className="text-sm">{message}</p> : null}
        {canEdit ? <ProgressButton className="btn btn-primary" pending={pending} type="submit">{pending ? "Saving" : "Save settings"}</ProgressButton> : null}
      </form>
      {workspace.role === "owner" ? <ApiKeys workspaceId={workspace.id} /> : null}
      {workspace.role === "owner" ? <DeleteBooks workspaceId={workspace.id} onDeleted={onSaved} /> : null}
    </main>
  )
}

function ApiKeys({ workspaceId }: { workspaceId: string }) {
  const auth = useAuth()
  const [name, setName] = useState("")
  const [token, setToken] = useState("")
  const [keys, setKeys] = useState<Array<{ id: string; name: string; prefix: string }>>([])
  const [message, setMessage] = useState("")

  useEffect(() => {
    request<{ data: Array<{ id: string; name: string; prefix: string }> }>(`/v1/workspaces/${workspaceId}/api-keys`, { token: auth.accessToken })
      .then((page) => setKeys(page.data))
      .catch((err: unknown) => setMessage(err instanceof Error ? err.message : "Could not load API keys."))
  }, [auth.accessToken, workspaceId, token])

  async function create(event: FormEvent) {
    event.preventDefault()
    setMessage("")
    try {
      const created = await request<{ token: string }>(`/v1/workspaces/${workspaceId}/api-keys`, {
        method: "POST",
        token: auth.accessToken,
        body: { name },
      })
      setToken(created.token)
      setName("")
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not create the key.")
    }
  }

  return (
    <section className="mt-12 grid gap-4 border-t border-line pt-8">
      <h2 className="text-2xl">API keys</h2>
      <p className="text-sm text-muted">A key can read this workspace. It cannot allocate a payment or change an invoice. The token is shown once.</p>
      <form className="flex flex-wrap items-end gap-3" onSubmit={create}>
        <label className="field"><span>Name</span><input value={name} onChange={(event) => setName(event.target.value)} required /></label>
        <button className="btn btn-secondary" type="submit">Create key</button>
      </form>
      {token ? <p className="break-all text-sm">Copy this token now. It will not be shown again. {token}</p> : null}
      {message ? <p role="status" className="text-sm">{message}</p> : null}
      <ul className="text-sm">
        {keys.map((key) => <li key={key.id}>{key.name} · {key.prefix}</li>)}
      </ul>
    </section>
  )
}

function DeleteBooks({ workspaceId, onDeleted }: { workspaceId: string; onDeleted: () => Promise<void> }) {
  const auth = useAuth()
  const [password, setPassword] = useState("")
  const [message, setMessage] = useState("")
  const [pending, setPending] = useState(false)

  async function deleteRecords() {
    setPending(true)
    setMessage("")
    try {
      await request(`/v1/workspaces/${workspaceId}/data-deletion`, { token: auth.accessToken, body: { password } })
      setPassword("")
      await onDeleted()
      setMessage("Financial records were deleted. The workspace and its members remain.")
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not delete the financial records.")
    } finally {
      setPending(false)
    }
  }

  return (
    <form className="mt-12 grid gap-4 border-t border-line pt-8" onSubmit={(event) => event.preventDefault()}>
      <h2 className="text-2xl">Delete financial records</h2>
      <p className="text-sm text-muted">Enter your password. Invoices, payments, imports, and allocations are removed. Workspace settings stay.</p>
      <label className="field"><span>Password</span><input type="password" value={password} onChange={(event) => setPassword(event.target.value)} required /></label>
      {message ? <p role="status" className="text-sm">{message}</p> : null}
      <HoldConfirm label="Hold to delete" disabled={pending || password.length === 0} onConfirm={() => void deleteRecords()} />
    </form>
  )
}

function AccountSettings() {
  const auth = useAuth()
  const [name, setName] = useState(auth.user?.display_name ?? "")
  const [current, setCurrent] = useState("")
  const [next, setNext] = useState("")
  const [message, setMessage] = useState("")

  async function saveName(event: FormEvent) {
    event.preventDefault()
    setMessage("")
    try {
      await request("/v1/me", { method: "PATCH", token: auth.accessToken, body: { display_name: name } })
      await auth.refreshUser()
      setMessage("Name saved.")
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not save your name.")
    }
  }

  async function savePassword(event: FormEvent) {
    event.preventDefault()
    setMessage("")
    try {
      auth.applySession(await request<Session>("/v1/me/password", {
        token: auth.accessToken,
        body: { current_password: current, new_password: next },
      }))
      setCurrent("")
      setNext("")
      setMessage("Password updated.")
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not change the password.")
    }
  }

  return (
    <main className="max-w-xl">
      <h1 className="text-4xl">Account</h1>
      <p className="mt-3 text-muted">{auth.user?.email}</p>
      <form className="mt-8 grid gap-4" onSubmit={saveName}>
        <label className="field"><span>Display name</span><input value={name} onChange={(e) => setName(e.target.value)} /></label>
        <button className="btn btn-secondary w-fit" type="submit">Save name</button>
      </form>
      {auth.mode === "hmac" ? (
        <form className="mt-10 grid gap-4" onSubmit={savePassword}>
          <h2 className="text-2xl">Password</h2>
          <label className="field"><span>Current password</span><input type="password" value={current} onChange={(e) => setCurrent(e.target.value)} /></label>
          <label className="field"><span>New password</span><input type="password" minLength={10} value={next} onChange={(e) => setNext(e.target.value)} /></label>
          <button className="btn btn-secondary w-fit" type="submit">Change password</button>
        </form>
      ) : <p className="mt-8 text-sm text-muted">Password changes are handled by Supabase when that mode is on.</p>}
      {message ? <p role="status" className="mt-4 text-sm">{message}</p> : null}
      <button className="btn btn-primary mt-10" type="button" onClick={() => void auth.logout()}>Sign out</button>
    </main>
  )
}
