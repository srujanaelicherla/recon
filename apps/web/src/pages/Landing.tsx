import { Link } from "react-router-dom"

export function Landing() {
  return (
    <div className="min-h-screen">
      <header className="mx-auto flex max-w-5xl items-center justify-between px-6 py-6">
        <Link to="/" className="serif text-2xl">Recon</Link>
        <nav className="flex items-center gap-3 text-sm">
          <Link to="/login" className="px-3 py-2">Sign in</Link>
          <Link to="/signup" className="btn btn-primary">Create account</Link>
        </nav>
      </header>
      <main className="hero mx-auto max-w-5xl px-6 pb-20">
        <p className="text-sm font-medium tracking-wide text-accent">Free beta · India first</p>
        <h1 className="mt-4 max-w-3xl text-5xl leading-tight md:text-6xl">Know where every payment went.</h1>
        <p className="mt-6 max-w-2xl text-lg leading-relaxed text-muted">
          Match bank transactions to invoices, see who still owes you, and keep a record your accountant can follow — without a weekend in a spreadsheet.
        </p>
        <div className="mt-8 flex flex-wrap gap-3">
          <Link to="/signup" className="btn btn-primary">Start a workspace</Link>
          <Link to="/login" className="btn btn-secondary">I already have an account</Link>
        </div>
        <p className="mt-6 max-w-2xl text-sm leading-relaxed text-muted">
          Create a workspace, issue an invoice, import a bank file, and export a reconciliation report. After sign-in you can open a labeled demonstration workspace instead of using your own records. Recon does not hold funds or take card payments.
        </p>
        <section className="mt-16 grid gap-4 md:grid-cols-3">
          {[
            ["Record what you billed", "Customers, invoice totals, and what is still outstanding."],
            ["Bring in the bank file", "Map the columns yourself. A repeated file will not be counted twice."],
            ["Confirm the match", "Exact matches are explained. Ambiguous ones wait for you."],
          ].map(([title, copy]) => (
            <article key={title} className="rounded-2xl border border-line bg-card p-6">
              <h2 className="text-2xl">{title}</h2>
              <p className="mt-3 leading-relaxed text-muted">{copy}</p>
            </article>
          ))}
        </section>
        <section className="mt-16 max-w-3xl">
          <h2 className="text-3xl">Privacy</h2>
          <p className="mt-4 leading-relaxed text-muted">
            Financial records stay in your workspace. The browser talks to Recon’s API. It does not receive a database administrator key. Local development can sign in without Supabase. Production refuses that development mode. Recon does not claim a security certification.
          </p>
        </section>
      </main>
    </div>
  )
}
