import { useEffect, useState } from "react"
import { request, type Page, type Suggestion } from "../api"
import { useAuth } from "../auth"
import { formatMoney, idempotencyKey } from "../money"

type Props = { workspaceId: string; currency: string; role: string }

export function ReconcilePage({ workspaceId, currency, role }: Props) {
  const auth = useAuth()
  const [suggestions, setSuggestions] = useState<Suggestion[] | null>(null)
  const [error, setError] = useState("")
  const [message, setMessage] = useState("")
  const canEdit = role === "owner" || role === "administrator" || role === "accountant"

  async function load() {
    const page = await request<Page<Suggestion>>(`/v1/workspaces/${workspaceId}/reconciliation/suggestions`, { token: auth.accessToken })
    setSuggestions(page.data)
  }

  useEffect(() => {
    let cancelled = false
    request<Page<Suggestion>>(`/v1/workspaces/${workspaceId}/reconciliation/suggestions`, { token: auth.accessToken })
      .then((page) => { if (!cancelled) setSuggestions(page.data) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load suggestions.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  async function generate() {
    setError("")
    try {
      const page = await request<Page<Suggestion>>(`/v1/workspaces/${workspaceId}/reconciliation/suggestions/generate`, { token: auth.accessToken, body: {} })
      setSuggestions(page.data)
      setMessage("Suggestions were refreshed. Nothing is posted until you confirm, unless automatic posting is on for a strict match.")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not generate suggestions.")
    }
  }

  async function confirm(suggestion: Suggestion) {
    setError("")
    try {
      await request(`/v1/workspaces/${workspaceId}/reconciliation/suggestions/${suggestion.id}/confirm`, {
        token: auth.accessToken,
        body: { allocations: suggestion.candidates.filter((line) => line.proposed_amount_minor > 0).map((line) => ({ invoice_id: line.invoice_id, amount_minor: line.proposed_amount_minor })) },
        idempotencyKey: idempotencyKey(`confirm:${suggestion.id}`),
      })
      setMessage("Allocation posted.")
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not confirm.")
    }
  }

  async function reject(suggestion: Suggestion) {
    setError("")
    try {
      await request(`/v1/workspaces/${workspaceId}/reconciliation/suggestions/${suggestion.id}/reject`, { token: auth.accessToken, body: {} })
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not reject.")
    }
  }

  return (
    <main className="max-w-3xl">
      <div className="flex items-end justify-between gap-4">
        <h1 className="text-4xl">Reconcile</h1>
        {canEdit ? <button className="btn btn-primary" type="button" onClick={() => void generate()}>Find matches</button> : null}
      </div>
      <p className="mt-3 text-muted">Scores are ranks, not probabilities. A tie lists every invoice and does not pick one.</p>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      {message ? <p className="mt-4 text-sm" role="status">{message}</p> : null}
      {suggestions === null ? <p className="mt-8">Loading suggestions…</p> : suggestions.length === 0 ? (
        <p className="mt-8 rounded-2xl border border-line bg-card p-6">No open suggestions. Import a credit, then find matches.</p>
      ) : (
        <ul className="mt-8 grid gap-4">
          {suggestions.map((suggestion) => (
            <li key={suggestion.id} className="rounded-2xl border border-line bg-card p-5">
              <p className="text-sm text-muted">{suggestion.action.split("_").join(" ")} · rank {suggestion.score}</p>
              <p className="mt-2">{suggestion.evidence?.reason || "Review the candidates."}</p>
              <ul className="mt-3 text-sm">
                {suggestion.candidates.map((line) => (
                  <li key={line.invoice_id} className="flex justify-between gap-4">
                    <span>{line.invoice_number}</span>
                    <span>{formatMoney(line.proposed_amount_minor, currency)}</span>
                  </li>
                ))}
              </ul>
              {canEdit ? (
                <div className="mt-4 flex gap-2">
                  <button className="btn btn-primary" type="button" onClick={() => void confirm(suggestion)}>Confirm</button>
                  <button className="btn" type="button" onClick={() => void reject(suggestion)}>Reject</button>
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </main>
  )
}
