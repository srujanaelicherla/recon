import { useEffect, useState, type FormEvent } from "react"
import { request, upload, type ImportBatch, type Page, type SourceAccount } from "../api"
import { useAuth } from "../auth"
import { formatMoney } from "../money"

type Props = { workspaceId: string; currency: string; role: string }

export function ImportsPage({ workspaceId, currency, role }: Props) {
  const auth = useAuth()
  const [accounts, setAccounts] = useState<SourceAccount[]>([])
  const [accountId, setAccountId] = useState("")
  const [name, setName] = useState("")
  const [batch, setBatch] = useState<ImportBatch | null>(null)
  const [error, setError] = useState("")
  const [message, setMessage] = useState("")
  const canEdit = role === "owner" || role === "administrator" || role === "accountant"

  useEffect(() => {
    let cancelled = false
    request<Page<SourceAccount>>(`/v1/workspaces/${workspaceId}/source-accounts`, { token: auth.accessToken })
      .then((page) => {
        if (cancelled) return
        setAccounts(page.data)
        if (page.data[0]) setAccountId(page.data[0].id)
      })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Could not load accounts.") })
    return () => { cancelled = true }
  }, [auth.accessToken, workspaceId])

  async function createAccount(event: FormEvent) {
    event.preventDefault()
    setError("")
    try {
      const account = await request<SourceAccount>(`/v1/workspaces/${workspaceId}/source-accounts`, {
        token: auth.accessToken, body: { display_name: name, kind: "bank" },
      })
      setAccounts((current) => [...current, account])
      setAccountId(account.id)
      setName("")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not add the account.")
    }
  }

  async function onFile(file: File) {
    setError("")
    setMessage("")
    try {
      const created = await upload<ImportBatch>(`/v1/workspaces/${workspaceId}/imports`, file, { source_account_id: accountId }, auth.accessToken)
      const mapped = await request<ImportBatch>(`/v1/workspaces/${workspaceId}/imports/${created.id}/mapping`, {
        token: auth.accessToken,
        body: {
          date_format: "DD/MM/YYYY", amount_mode: "split_columns",
          date_column: "Date", description_column: "Narration", reference_column: "Reference",
          debit_column: "Debit", credit_column: "Credit",
        },
      })
      setBatch(mapped)
    } catch (err) {
      setError(err instanceof Error ? err.message : "The file could not be imported.")
    }
  }

  async function confirm() {
    if (!batch) return
    setError("")
    try {
      await request(`/v1/workspaces/${workspaceId}/imports/${batch.id}/confirm`, { token: auth.accessToken, body: {} })
      for (let attempt = 0; attempt < 20; attempt += 1) {
        const current = await request<ImportBatch>(`/v1/workspaces/${workspaceId}/imports/${batch.id}`, { token: auth.accessToken })
        setBatch(current)
        if (current.status === "completed" || current.status === "failed") break
        await new Promise((resolve) => setTimeout(resolve, 400))
      }
      setMessage("Import finished. Rows marked skipped or needs review were left out of the cash total.")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not confirm the import.")
    }
  }

  async function deleteFile() {
    if (!batch) return
    setError("")
    try {
      await request(`/v1/workspaces/${workspaceId}/imports/${batch.id}/file`, { method: "DELETE", token: auth.accessToken })
      setMessage("The uploaded file was deleted. Imported transactions stay until the workspace data is deleted.")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not delete the file.")
    }
  }

  async function decide(rowId: string, decision: "skip" | "import_as_new") {
    if (!batch) return
    setError("")
    try {
      await request(`/v1/workspaces/${workspaceId}/imports/${batch.id}/rows/${rowId}/decision`, {
        token: auth.accessToken, body: { decision },
      })
      setBatch(await request<ImportBatch>(`/v1/workspaces/${workspaceId}/imports/${batch.id}`, { token: auth.accessToken }))
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save that decision.")
    }
  }

  return (
    <main className="max-w-3xl">
      <h1 className="text-4xl">Imports</h1>
      <p className="mt-3 text-muted">Upload a CSV with Date, Narration, Debit, Credit, and Reference. Dates are read as DD/MM/YYYY. The same file for this account is rejected.</p>
      {error ? <p role="alert" className="mt-4 text-sm text-danger">{error}</p> : null}
      {message ? <p className="mt-4 text-sm" role="status">{message}</p> : null}
      {canEdit ? (
        <form className="mt-6 flex flex-wrap items-end gap-3" onSubmit={createAccount}>
          <label className="field"><span>New account</span><input value={name} onChange={(event) => setName(event.target.value)} required /></label>
          <button className="btn" type="submit">Add account</button>
        </form>
      ) : null}
      {accounts.length > 0 && canEdit ? (
        <div className="mt-6 grid gap-3">
          <label className="field"><span>Account</span>
            <select value={accountId} onChange={(event) => setAccountId(event.target.value)}>
              {accounts.map((account) => <option key={account.id} value={account.id}>{account.display_name}</option>)}
            </select>
          </label>
          <label className="field"><span>Statement file</span>
            <input type="file" accept=".csv,.xlsx,text/csv" onChange={(event) => { const file = event.target.files?.[0]; if (file) void onFile(file) }} />
          </label>
        </div>
      ) : null}
      {batch ? (
        <section className="mt-8">
          <h2 className="text-2xl">{batch.original_filename}</h2>
          <p className="mt-2 text-sm text-muted">Status {batch.status}</p>
          <ul className="mt-4 divide-y divide-line rounded-2xl border border-line bg-card">
            {(batch.rows ?? []).map((row) => (
              <li key={row.id} className="px-5 py-4">
                <p>{row.parsed.description || "Row " + row.row_number}</p>
                <p className="text-sm text-muted">{row.status} · {row.duplicate_class} · {formatMoney(row.parsed.amount_minor ?? 0, currency)} {row.parsed.direction}</p>
                {row.status === "needs_review" && canEdit ? (
                  <div className="mt-3 flex gap-2">
                    <button className="btn" type="button" onClick={() => void decide(row.id, "import_as_new")}>Import as new</button>
                    <button className="btn" type="button" onClick={() => void decide(row.id, "skip")}>Skip</button>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
          {canEdit && batch.status === "previewed" ? <button className="btn btn-primary mt-4" type="button" onClick={() => void confirm()}>Confirm import</button> : null}
          {role === "owner" ? <button className="btn mt-4" type="button" onClick={() => void deleteFile()}>Delete uploaded file</button> : null}
        </section>
      ) : null}
    </main>
  )
}
