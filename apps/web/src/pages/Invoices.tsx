import { useEffect, useState, type FormEvent } from "react"
import { Link, useNavigate, useParams } from "react-router-dom"
import { request, type Customer, type Invoice, type Page } from "../api"
import { useAuth } from "../auth"
import { formatMoney, formatScaled, idempotencyKey, lineTotal, parseScaled } from "../money"
import { ProgressButton, SearchExpand, SkeletonHandoff } from "../motion"

type Props = { workspaceId: string; currency: string; role: string }

export function InvoiceList({ workspaceId, currency, role }: Props) {
  const auth = useAuth()
  const [invoices, setInvoices] = useState<Invoice[] | null>(null)
  const [error, setError] = useState("")
  const [query, setQuery] = useState("")
  const canEdit = canRecord(role)
  const visible = (invoices ?? []).filter((invoice) => `${invoice.number ?? "Draft"} ${labelState(invoice.derived_state)}`.toLowerCase().includes(query.trim().toLowerCase()))

  useEffect(() => {
    let cancelled = false
    request<Page<Invoice>>(`/v1/workspaces/${workspaceId}/invoices`, { token: auth.accessToken })
      .then((page) => { if (!cancelled) setInvoices(page.data) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load invoices.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  return (
    <main className="page">
      <div className="page-head">
        <h1>Invoices</h1>
        <div className="flex min-w-0 items-center gap-2">
          <SearchExpand value={query} onChange={setQuery} placeholder="Search invoices" />
          {canEdit ? <Link to="/app/invoices/new" className="btn btn-primary">New invoice</Link> : null}
        </div>
      </div>
      <p className="mt-3 text-muted">Totals are calculated in {currency} minor units and shown after the server saves them.</p>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      <SkeletonHandoff ready={invoices !== null} lines={5}>
      {invoices !== null && invoices.length === 0 ? (
        <p className="rounded-2xl border border-line bg-card p-6">No invoices yet. A draft stays private until you issue it.</p>
      ) : invoices !== null ? (
        <ul className="divide-y divide-line rounded-2xl border border-line bg-card">
          {visible.map((invoice) => (
            <li key={invoice.id}>
              <Link to={`/app/invoices/${invoice.id}`} className="flex items-baseline justify-between gap-4 px-5 py-4">
                <span>
                  <span className="font-medium">{invoice.number || "Draft"}</span>
                  <span className="mt-1 block text-sm text-muted">{labelState(invoice.derived_state)}</span>
                </span>
                <span>{formatMoney(invoice.outstanding_minor, invoice.currency)}</span>
              </Link>
            </li>
          ))}
        </ul>
      ) : null}
      </SkeletonHandoff>
    </main>
  )
}

export function InvoiceEditor({ workspaceId, currency, role }: Props) {
  const auth = useAuth()
  const navigate = useNavigate()
  const [customers, setCustomers] = useState<Customer[]>([])
  const [customerId, setCustomerId] = useState("")
  const [description, setDescription] = useState("")
  const [quantity, setQuantity] = useState("1")
  const [price, setPrice] = useState("")
  const [tax, setTax] = useState("18")
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)

  useEffect(() => {
    let cancelled = false
    request<Page<Customer>>(`/v1/workspaces/${workspaceId}/customers`, { token: auth.accessToken })
      .then((page) => {
        if (cancelled) return
        setCustomers(page.data)
        if (page.data[0]) setCustomerId(page.data[0].id)
      })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load customers.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  if (!canRecord(role)) return <main><p>Your role can view invoices. An owner, administrator, or accountant can create one.</p></main>

  const quantityMicros = parseScaled(quantity, 6)
  const unitMinor = parseScaled(price, 2)
  const taxBps = parseScaled(tax, 2)
  const preview = quantityMicros !== null && unitMinor !== null && taxBps !== null && taxBps <= 10_000
    ? lineTotal(quantityMicros, unitMinor, 0, taxBps)
    : null

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    if (quantityMicros === null || unitMinor === null || taxBps === null || taxBps > 10_000) {
      setError("Check the quantity, price, and tax. Use at most 6 decimal places for quantity and 2 for money.")
      return
    }
    setPending(true)
    setError("")
    try {
      const invoice = await request<Invoice>(`/v1/workspaces/${workspaceId}/invoices`, {
        token: auth.accessToken,
        body: {
          customer_id: customerId,
          currency,
          lines: [{
            description,
            quantity_micros: quantityMicros,
            unit_amount_minor: unitMinor,
            tax_rate_bps: taxBps,
          }],
        },
      })
      navigate(`/app/invoices/${invoice.id}`)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the draft.")
    } finally {
      setPending(false)
    }
  }

  return (
    <main className="max-w-xl">
      <h1 className="text-4xl">New invoice</h1>
      <p className="mt-3 text-muted">This saves a draft. The total below is a preview; the invoice page shows the amount the server stored.</p>
      {customers.length === 0 && !error ? <p className="mt-6">Add a customer before creating an invoice. <Link className="underline" to="/app/customers">Customers</Link></p> : (
        <form className="mt-8 grid gap-4" onSubmit={onSubmit}>
          <label className="field"><span>Customer</span>
            <select required value={customerId} onChange={(e) => setCustomerId(e.target.value)}>
              {customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.display_name}</option>)}
            </select>
          </label>
          <label className="field"><span>Description</span><input required value={description} onChange={(e) => setDescription(e.target.value)} /></label>
          <label className="field"><span>Quantity</span><input required value={quantity} onChange={(e) => setQuantity(e.target.value)} /></label>
          <label className="field"><span>Price ({currency})</span><input required inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} /></label>
          <label className="field"><span>Tax percent</span><input required inputMode="decimal" value={tax} onChange={(e) => setTax(e.target.value)} /></label>
          <p className="text-sm text-muted">Preview {preview === null ? "—" : formatMoney(preview, currency)}. GST of 18% is 18, not 0.18.</p>
          {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
          <ProgressButton className="btn btn-primary w-fit" pending={pending} disabled={customers.length === 0} type="submit">{pending ? "Saving" : "Save draft"}</ProgressButton>
        </form>
      )}
    </main>
  )
}

export function InvoiceDetail({ workspaceId, currency, role }: Props) {
  const auth = useAuth()
  const { invoiceId } = useParams()
  const [invoice, setInvoice] = useState<Invoice | null>(null)
  const [error, setError] = useState("")
  const [message, setMessage] = useState("")
  const [link, setLink] = useState("")
  const [creditAmount, setCreditAmount] = useState("")
  const [creditReason, setCreditReason] = useState("")
  const [pending, setPending] = useState(false)
  const canEdit = canRecord(role)

  useEffect(() => {
    let cancelled = false
    request<Invoice>(`/v1/workspaces/${workspaceId}/invoices/${invoiceId}`, { token: auth.accessToken })
      .then((body) => { if (!cancelled) setInvoice(body) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load the invoice.") })
    return () => { cancelled = true }
  }, [auth.accessToken, invoiceId, workspaceId])

  async function remind() {
    if (!invoice) return
    setPending(true)
    setError("")
    setMessage("")
    try {
      await request(`/v1/workspaces/${workspaceId}/invoices/${invoice.id}/reminders`, {
        method: "POST",
        token: auth.accessToken,
        body: {},
      })
      setMessage("The reminder is stored. No email was sent.")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not store the reminder.")
    } finally {
      setPending(false)
    }
  }

  async function issue() {
    if (!invoice) return
    setPending(true)
    setError("")
    try {
      setInvoice(await request<Invoice>(`/v1/workspaces/${workspaceId}/invoices/${invoice.id}/issue`, {
        method: "POST",
        token: auth.accessToken,
        body: {},
        idempotencyKey: idempotencyKey(`issue:${invoice.id}`),
      }))
      setMessage("Issued.")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not issue the invoice.")
    } finally {
      setPending(false)
    }
  }

  async function createLink() {
    if (!invoice) return
    setPending(true)
    setError("")
    try {
      const body = await request<{ token: string }>(`/v1/workspaces/${workspaceId}/invoices/${invoice.id}/link`, {
        method: "POST",
        token: auth.accessToken,
        body: {},
        idempotencyKey: idempotencyKey(`link:${invoice.id}`),
      })
      setLink(`${window.location.origin}/i/${body.token}`)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create the link.")
    } finally {
      setPending(false)
    }
  }

  async function credit(event: FormEvent) {
    event.preventDefault()
    if (!invoice) return
    const amount = parseScaled(creditAmount, 2)
    if (amount === null || amount < 1) {
      setError("Enter the credit in " + currency + " with at most 2 decimal places.")
      return
    }
    setPending(true)
    setError("")
    try {
      const body = await request<{ invoice: Invoice }>(`/v1/workspaces/${workspaceId}/invoices/${invoice.id}/credit-notes`, {
        token: auth.accessToken,
        body: { amount_minor: amount, reason: creditReason },
        idempotencyKey: idempotencyKey(`credit:${invoice.id}:${amount}:${creditReason}`),
      })
      setInvoice(body.invoice)
      setMessage("Credit note issued.")
      setCreditAmount("")
      setCreditReason("")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not issue the credit note.")
    } finally {
      setPending(false)
    }
  }

  if (error && !invoice) return <main><p role="alert">{error}</p></main>
  if (!invoice) return <main><SkeletonHandoff ready={false} lines={6}><span /></SkeletonHandoff></main>

  return (
    <main className="max-w-2xl">
      <p className="text-sm text-muted">{labelState(invoice.derived_state)} · {invoice.currency}</p>
      <h1 className="mt-2 text-4xl">{invoice.number || "Draft"}</h1>
      {invoice.data_origin === "demo" ? <p className="mt-2 text-sm font-medium">Demonstration data</p> : null}
      <p className="mt-6 text-3xl">{formatMoney(invoice.outstanding_minor, invoice.currency)} outstanding</p>
      <p className="mt-2 text-sm text-muted">
        Subtotal {formatMoney(invoice.subtotal_minor, invoice.currency)}
        {" · "}tax {formatMoney(invoice.tax_minor, invoice.currency)}
        {" · "}total {formatMoney(invoice.total_minor, invoice.currency)}
        {invoice.credited_minor > 0 ? ` · credits ${formatMoney(invoice.credited_minor, invoice.currency)}` : ""}
      </p>
      <ul className="mt-8 divide-y divide-line rounded-2xl border border-line bg-card">
        {invoice.lines.map((line) => (
          <li key={line.id} className="flex justify-between gap-4 px-5 py-4">
            <span>{line.description}<span className="block text-sm text-muted">{formatScaled(line.quantity_micros, 6)} × {formatMoney(line.unit_amount_minor, invoice.currency)} · tax {(line.tax_rate_bps / 100).toFixed(2)}%</span></span>
            <span>{formatMoney(line.line_total_minor, invoice.currency)}</span>
          </li>
        ))}
      </ul>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      {message ? <p role="status" className="mt-4 text-sm">{message}</p> : null}
      {canEdit && invoice.status === "draft" ? <button className="btn btn-primary mt-8" type="button" disabled={pending} onClick={() => void issue()}>{pending ? "Working…" : "Issue invoice"}</button> : null}
      {canEdit && invoice.status === "issued" ? (
        <div className="mt-8 grid gap-4">
          <button className="btn btn-secondary w-fit" type="button" disabled={pending} onClick={() => void createLink()}>Create public link</button>
          <button className="btn btn-secondary w-fit" type="button" disabled={pending} onClick={() => void remind()}>Store a reminder</button>
          {link ? <p className="break-all text-sm">Share this link. Creating another link replaces it. <a className="underline" href={link}>{link}</a></p> : null}
          <form className="grid max-w-md gap-4" onSubmit={credit}>
            <h2 className="text-2xl">Credit note</h2>
            <label className="field"><span>Amount ({currency})</span><input value={creditAmount} onChange={(e) => setCreditAmount(e.target.value)} /></label>
            <label className="field"><span>Reason</span><input required value={creditReason} onChange={(e) => setCreditReason(e.target.value)} /></label>
            <button className="btn btn-secondary w-fit" disabled={pending} type="submit">Issue credit note</button>
          </form>
        </div>
      ) : null}
      <p className="mt-8 text-sm"><Link className="underline" to="/app/invoices">All invoices</Link></p>
    </main>
  )
}

function canRecord(role: string) {
  return role === "owner" || role === "administrator" || role === "accountant"
}

function labelState(state: string) {
  switch (state) {
    case "partially_paid": return "Partially paid"
    case "unpaid": return "Unpaid"
    case "paid": return "Paid"
    case "overdue": return "Overdue"
    case "draft": return "Draft"
    case "cancelled": return "Cancelled"
    default: return state
  }
}
