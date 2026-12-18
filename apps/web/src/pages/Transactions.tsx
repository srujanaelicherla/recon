import { useEffect, useState } from "react"
import { request, type BankTransaction, type Page } from "../api"
import { useAuth } from "../auth"
import { formatMoney } from "../money"

export function TransactionsPage({ workspaceId }: { workspaceId: string }) {
  const auth = useAuth()
  const [rows, setRows] = useState<BankTransaction[] | null>(null)
  const [error, setError] = useState("")

  useEffect(() => {
    let cancelled = false
    request<Page<BankTransaction>>(`/v1/workspaces/${workspaceId}/transactions`, { token: auth.accessToken })
      .then((page) => { if (!cancelled) setRows(page.data) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load transactions.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  return (
    <main className="max-w-3xl">
      <h1 className="text-4xl">Transactions</h1>
      <p className="mt-3 text-muted">Imported statement rows. A possible duplicate stays off this list until you import it as new.</p>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      {rows === null ? <p className="mt-8">Loading transactions…</p> : rows.length === 0 ? (
        <p className="mt-8 rounded-2xl border border-line bg-card p-6">No transactions yet.</p>
      ) : (
        <ul className="mt-8 divide-y divide-line rounded-2xl border border-line bg-card">
          {rows.map((row) => (
            <li key={row.id} className="flex items-baseline justify-between gap-4 px-5 py-4">
              <span>
                <span className="font-medium">{row.description}</span>
                <span className="mt-1 block text-sm text-muted">{row.posted_on} · {row.direction} · {row.status}</span>
              </span>
              <span>{formatMoney(row.amount_minor, row.currency)}</span>
            </li>
          ))}
        </ul>
      )}
    </main>
  )
}
