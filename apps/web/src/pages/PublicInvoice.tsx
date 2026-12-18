import { useEffect, useState } from "react"
import { Link, useParams } from "react-router-dom"
import { request, type PublicInvoice } from "../api"
import { formatMoney, formatScaled } from "../money"
import { SkeletonHandoff } from "../motion"

export function PublicInvoicePage() {
  const { token } = useParams()
  const [invoice, setInvoice] = useState<PublicInvoice | null>(null)
  const [error, setError] = useState("")

  useEffect(() => {
    if (!token) return
    let cancelled = false
    request<PublicInvoice>(`/v1/public/invoices/${token}`)
      .then((body) => { if (!cancelled) setInvoice(body) })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "This link is not available.") })
    return () => { cancelled = true }
  }, [token])

  return (
    <main className="mx-auto max-w-2xl px-6 py-16">
      <p className="serif text-2xl">Recon</p>
      {error ? <p role="alert" className="mt-8">{error}</p> : null}
      <SkeletonHandoff ready={invoice !== null || error !== ""} lines={5}>
      {invoice ? (
        <>
          <p className="mt-8 text-sm text-muted">{invoice.business_name}</p>
          {invoice.data_origin === "demo" ? <p className="mt-2 text-sm font-medium">Demonstration data</p> : null}
          <h1 className="mt-2 text-4xl">{invoice.number}</h1>
          <p className="mt-3 text-muted">Billed to {invoice.customer_name}</p>
          <p className="mt-6 text-3xl">{formatMoney(invoice.outstanding_minor, invoice.currency)} outstanding</p>
          <p className="mt-2 text-sm text-muted">Invoice total {formatMoney(invoice.total_minor, invoice.currency)}{invoice.due_date ? ` · due ${invoice.due_date}` : ""}</p>
          <ul className="mt-8 divide-y divide-line rounded-2xl border border-line bg-card">
            {invoice.lines.map((line, index) => (
              <li key={`${line.description}-${index}`} className="flex justify-between gap-4 px-5 py-4">
                <span>{line.description}<span className="block text-sm text-muted">{formatScaled(line.quantity_micros, 6)} × {formatMoney(line.unit_amount_minor, invoice.currency)}</span></span>
                <span>{formatMoney(line.line_total_minor, invoice.currency)}</span>
              </li>
            ))}
          </ul>
          {invoice.payment_instructions ? <p className="mt-6 whitespace-pre-wrap text-sm">{invoice.payment_instructions}</p> : null}
          <p className="mt-8 text-sm text-muted">This page shows one invoice. It does not show the rest of the workspace.</p>
        </>
      ) : null}
      </SkeletonHandoff>
      <p className="mt-10 text-sm"><Link to="/" className="underline">Recon</Link></p>
    </main>
  )
}
