import { useEffect, useState, type FormEvent } from "react"
import { request, type Customer, type Page } from "../api"
import { formatMoney } from "../money"
import { ProgressButton, SearchExpand, SkeletonHandoff } from "../motion"
import { useAuth } from "../auth"

export function Customers({ workspaceId, currency, role }: { workspaceId: string; currency: string; role: string }) {
  const auth = useAuth()
  const [customers, setCustomers] = useState<Customer[] | null>(null)
  const [error, setError] = useState("")
  const [name, setName] = useState("")
  const [email, setEmail] = useState("")
  const [terms, setTerms] = useState("15")
  const [pending, setPending] = useState(false)
  const [query, setQuery] = useState("")
  const visible = (customers ?? []).filter((customer) => `${customer.display_name} ${customer.email}`.toLowerCase().includes(query.trim().toLowerCase()))

  async function load() {
    const page = await request<Page<Customer>>(`/v1/workspaces/${workspaceId}/customers`, { token: auth.accessToken })
    setCustomers(page.data)
  }

  useEffect(() => {
    let cancelled = false
    request<Page<Customer>>(`/v1/workspaces/${workspaceId}/customers`, { token: auth.accessToken })
      .then((page) => { if (!cancelled) setCustomers(page.data) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load customers.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setPending(true)
    setError("")
    try {
      await request(`/v1/workspaces/${workspaceId}/customers`, {
        token: auth.accessToken,
        body: { display_name: name, email, payment_terms_days: Number(terms) || 0 },
      })
      setName("")
      setEmail("")
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the customer.")
    } finally {
      setPending(false)
    }
  }

  const canEdit = role === "owner" || role === "administrator" || role === "accountant"
  return (
    <main className="page">
      <div className="page-head">
        <h1>Customers</h1>
        <SearchExpand value={query} onChange={setQuery} placeholder="Search customers" />
      </div>
      <p className="mt-3 text-muted">Outstanding amounts come from issued invoices in {currency}. Nothing here is estimated.</p>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      <SkeletonHandoff ready={customers !== null} lines={4}>
      {customers !== null && customers.length === 0 ? (
        <p className="rounded-2xl border border-line bg-card p-6">No customers yet. Add the person or business you bill.</p>
      ) : customers !== null ? (
        <ul className="divide-y divide-line rounded-2xl border border-line bg-card">
          {visible.map((customer) => (
            <li key={customer.id} className="flex items-baseline justify-between gap-4 px-5 py-4">
              <div>
                <p className="font-medium">{customer.display_name}</p>
                <p className="text-sm text-muted">{customer.email || "No email"} · {customer.payment_terms_days} day terms</p>
              </div>
              <p className="text-sm">{formatMoney(customer.outstanding_minor, customer.currency)} outstanding</p>
            </li>
          ))}
        </ul>
      ) : null}
      </SkeletonHandoff>
      {canEdit ? (
        <form className="mt-10 grid max-w-lg gap-4" onSubmit={onSubmit}>
          <h2 className="text-2xl">Add a customer</h2>
          <label className="field"><span>Name</span><input required value={name} onChange={(e) => setName(e.target.value)} /></label>
          <label className="field"><span>Email, optional</span><input type="email" value={email} onChange={(e) => setEmail(e.target.value)} /></label>
          <label className="field"><span>Payment terms in days</span><input type="number" min={0} max={365} value={terms} onChange={(e) => setTerms(e.target.value)} /></label>
          <ProgressButton className="btn btn-primary w-fit" pending={pending} type="submit">{pending ? "Saving" : "Save customer"}</ProgressButton>
        </form>
      ) : null}
    </main>
  )
}
