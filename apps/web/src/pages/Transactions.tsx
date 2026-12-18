import { useEffect, useState } from "react"
import { request, type BankTransaction, type Page } from "../api"
import { useAuth } from "../auth"
import { formatMoney } from "../money"
import { SearchExpand, SkeletonHandoff } from "../motion"

export function TransactionsPage({ workspaceId }: { workspaceId: string }) {
  const auth = useAuth()
  const [rows, setRows] = useState<BankTransaction[] | null>(null)
  const [error, setError] = useState("")
  const [query, setQuery] = useState("")
  const visible = (rows ?? []).filter((row) => `${row.description} ${row.reference ?? ""}`.toLowerCase().includes(query.trim().toLowerCase()))

  useEffect(() => {
    let cancelled = false
    request<Page<BankTransaction>>(`/v1/workspaces/${workspaceId}/transactions`, { token: auth.accessToken })
      .then((page) => { if (!cancelled) setRows(page.data) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load transactions.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  return (
    <main className="page">
      <div className="page-head">
        <h1>Transactions</h1>
        <SearchExpand value={query} onChange={setQuery} placeholder="Search transactions" />
      </div>
      <p className="mt-3 text-muted">Imported statement rows. A possible duplicate stays off this list until you import it as new.</p>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      <SkeletonHandoff ready={rows !== null} lines={5}>
      {rows !== null && rows.length === 0 ? (
        <p className="rounded-2xl border border-line bg-card p-6">No transactions yet.</p>
      ) : rows !== null ? (
        <ul className="divide-y divide-line rounded-2xl border border-line bg-card">
          {visible.map((row) => (
            <li key={row.id} className="flex items-baseline justify-between gap-4 px-5 py-4">
              <span>
                <span className="font-medium">{row.description}</span>
                <span className="mt-1 block text-sm text-muted">{row.posted_on} · {row.direction} · {row.status}</span>
              </span>
              <span>{formatMoney(row.amount_minor, row.currency)}</span>
            </li>
          ))}
        </ul>
      ) : null}
      </SkeletonHandoff>
    </main>
  )
}
