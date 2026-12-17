import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Link, NavLink, Navigate, Route, Routes } from "react-router-dom"
import { request, type Invoice, type Page, type Session, type Workspace } from "../api"
import { useAuth } from "../auth"
import { formatMoney } from "../money"
import { Customers } from "./Customers"
import { InvoiceDetail, InvoiceEditor, InvoiceList } from "./Invoices"

const soon = ["Transactions", "Imports", "Reconcile", "Reports"]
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
    return <main className="p-8"><p>Loading your workspace…</p></main>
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
        <Route path="settings" element={<WorkspaceSettings workspace={active} onSaved={load} />} />
        <Route path="account" element={<AccountSettings />} />
        <Route path="new" element={<Onboarding onCreated={load} embedded />} />
        <Route path="*" element={<Navigate to="/app" replace />} />
      </Routes>
    </Shell>
  )
}

function Shell({ workspaces, active, onSwitch, children }: {
  workspaces: Workspace[]
  active: Workspace
  onSwitch: (id: string) => Promise<void>
  children: ReactNode
}) {
  return (
    <div className="min-h-screen md:grid md:grid-cols-[16rem_1fr]">
      <aside className="border-b border-line bg-card px-4 py-5 md:min-h-screen md:border-b-0 md:border-r">
        <Link to="/" className="serif px-2 text-2xl">Recon</Link>
        <label className="field mt-6 px-2">
          <span>Workspace</span>
          <select value={active.id} onChange={(event) => void onSwitch(event.target.value)}>
            {workspaces.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select>
        </label>
        <Link to="/app/new" className="mt-3 block px-2 text-sm underline">New workspace</Link>
        <nav className="mt-8 grid gap-1 text-sm" aria-label="Workspace">
          <NavLink to="/app" end className="rounded-lg px-2 py-2 hover:bg-paper">Overview</NavLink>
          <NavLink to="/app/customers" className="rounded-lg px-2 py-2 hover:bg-paper">Customers</NavLink>
          <NavLink to="/app/invoices" className="rounded-lg px-2 py-2 hover:bg-paper">Invoices</NavLink>
          {soon.map((label) => (
            <button key={label} type="button" className="nav-soon rounded-lg px-2 py-2 text-left" disabled aria-disabled="true">
              {label} <span className="text-xs uppercase tracking-wide">Soon</span>
            </button>
          ))}
          <NavLink to="/app/settings" className="rounded-lg px-2 py-2 hover:bg-paper">Business settings</NavLink>
          <NavLink to="/app/account" className="rounded-lg px-2 py-2 hover:bg-paper">Account</NavLink>
        </nav>
      </aside>
      <div className="px-6 py-8 md:px-10">{children}</div>
    </div>
  )
}

function Overview({ workspace }: { workspace: Workspace }) {
  const auth = useAuth()
  const [invoices, setInvoices] = useState<Invoice[] | null>(null)
  const [more, setMore] = useState(false)
  const [error, setError] = useState("")

  useEffect(() => {
    let cancelled = false
    request<Page<Invoice>>(`/v1/workspaces/${workspace.id}/invoices`, { token: auth.accessToken })
      .then((page) => {
        if (cancelled) return
        setInvoices(page.data)
        setMore(page.page.has_more)
      })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load invoices.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspace.id])

  const issued = (invoices ?? []).filter((invoice) => invoice.status === "issued" && invoice.currency === workspace.base_currency)
  const outstanding = issued.reduce((sum, invoice) => sum + invoice.outstanding_minor, 0)

  return (
    <main>
      <p className="text-sm text-muted">{workspace.role} · {workspace.base_currency} · {workspace.timezone}</p>
      <h1 className="mt-2 text-4xl">{workspace.name}</h1>
      {workspace.data_origin === "demo" ? <p className="mt-3 text-sm font-medium">Demonstration data</p> : null}
      <section className="mt-8 max-w-2xl rounded-2xl border border-line bg-card p-6">
        {error ? <p role="alert">{error}</p> : null}
        {invoices === null && !error ? <p>Loading invoices…</p> : null}
        {invoices && invoices.length === 0 ? (
          <>
            <h2 className="text-2xl">No invoices yet</h2>
            <p className="mt-3 leading-relaxed text-muted">
              Add a customer, then save a draft. Bank transactions are not in this build, so this page does not show cash received.
            </p>
          </>
        ) : null}
        {invoices && invoices.length > 0 ? (
          <>
            {issued.length === 0 ? <h2 className="text-2xl">Drafts only</h2> : <h2 className="text-2xl">{formatMoney(outstanding, workspace.base_currency)} outstanding</h2>}
            <p className="mt-3 text-sm text-muted">
              {issued.length === 0
                ? "Nothing has been issued, so there is no receivable yet."
                : `Sum of issued ${workspace.base_currency} invoices on this page.${more ? " Older invoices are not included." : ""} Payments are not recorded yet, so credits are the only reductions.`}
            </p>
            <ul className="mt-4 grid gap-2 text-sm">
              {issued.slice(0, 5).map((invoice) => (
                <li key={invoice.id} className="flex justify-between gap-4">
                  <Link to={`/app/invoices/${invoice.id}`} className="underline">{invoice.number}</Link>
                  <span>{formatMoney(invoice.outstanding_minor, invoice.currency)}</span>
                </li>
              ))}
            </ul>
          </>
        ) : null}
        <p className="mt-4 text-sm text-muted">Automatic match posting is {workspace.auto_confirm_strict ? "on" : "off"}.</p>
      </section>
    </main>
  )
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
      <p className="mt-3 mb-8 text-muted">Defaults suit an Indian business. You can change the currency and time zone. Totals are never added across currencies.</p>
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
        <button className="btn btn-primary" disabled={pending} type="submit">{pending ? "Saving…" : "Create workspace"}</button>
      </form>
    </main>
  )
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
        <label className="flex items-center gap-2 text-sm">
          <input disabled={!canEdit} type="checkbox" checked={form.auto_confirm_strict} onChange={(e) => setForm({ ...form, auto_confirm_strict: e.target.checked })} />
          Automatically post strict matches when reconciliation exists
        </label>
        {message ? <p role="status" className="text-sm">{message}</p> : null}
        {canEdit ? <button className="btn btn-primary" disabled={pending} type="submit">{pending ? "Saving…" : "Save settings"}</button> : null}
      </form>
    </main>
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
