import { useState, type FormEvent, type ReactNode } from "react"
import { Link, Navigate } from "react-router-dom"
import { useAuth } from "../auth"
import { ProgressButton, SkeletonHandoff } from "../motion"

export function LoginPage() {
  const auth = useAuth()
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [message, setMessage] = useState("")
  const [pending, setPending] = useState(false)
  if (auth.user) return <Navigate to="/app" replace />
  if (auth.loading) return <main className="stage"><SkeletonHandoff ready={false} lines={4}><span /></SkeletonHandoff></main>

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setPending(true)
    setMessage("")
    try {
      await auth.login(email, password)
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Sign-in failed.")
    } finally {
      setPending(false)
    }
  }

  return (
    <AuthLayout title="Sign in" subtitle="Use the email and password for this Recon workspace.">
      {auth.mode === "supabase" && !auth.supabase ? <SupabaseInstructions /> : (
        <form className="grid gap-4" onSubmit={onSubmit}>
          <label className="field"><span>Email</span><input type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} /></label>
          <label className="field"><span>Password</span><input type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} /></label>
          {message ? <p role="alert" className="text-sm text-danger">{message}</p> : null}
          {auth.mode === "hmac" ? <p className="text-sm text-muted">Password reset email is available when Supabase Auth is configured. This local mode uses the password you chose when you registered.</p> : null}
          <ProgressButton className="btn btn-primary" type="submit" pending={pending}>{pending ? "Signing in" : "Sign in"}</ProgressButton>
        </form>
      )}
      {auth.mode === "supabase" && auth.supabase ? <GoogleButton /> : null}
      <p className="mt-6 text-sm">New to Recon? <Link to="/signup" className="underline">Create an account</Link></p>
    </AuthLayout>
  )
}

export function SignupPage() {
  const auth = useAuth()
  const [displayName, setDisplayName] = useState("")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [message, setMessage] = useState("")
  const [pending, setPending] = useState(false)
  if (auth.user) return <Navigate to="/app" replace />
  if (auth.loading) return <main className="stage"><SkeletonHandoff ready={false} lines={4}><span /></SkeletonHandoff></main>

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setPending(true)
    setMessage("")
    try {
      await auth.register({ email, password, displayName })
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "Could not create the account.")
    } finally {
      setPending(false)
    }
  }

  return (
    <AuthLayout title="Create your account" subtitle="A workspace for your own invoices and payments. No card required.">
      {auth.mode === "supabase" && !auth.supabase ? <SupabaseInstructions /> : (
        <form className="grid gap-4" onSubmit={onSubmit}>
          <label className="field"><span>Your name</span><input required value={displayName} onChange={(e) => setDisplayName(e.target.value)} /></label>
          <label className="field"><span>Email</span><input type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} /></label>
          <label className="field"><span>Password</span><input type="password" autoComplete="new-password" required minLength={10} value={password} onChange={(e) => setPassword(e.target.value)} /></label>
          {message ? <p role="alert" className="text-sm text-danger">{message}</p> : null}
          <ProgressButton className="btn btn-primary" type="submit" pending={pending}>{pending ? "Creating" : "Create account"}</ProgressButton>
        </form>
      )}
      <p className="mt-6 text-sm">Already registered? <Link to="/login" className="underline">Sign in</Link></p>
    </AuthLayout>
  )
}

function AuthLayout({ title, subtitle, children }: { title: string; subtitle: string; children: ReactNode }) {
  return (
    <main className="mx-auto grid min-h-screen max-w-md content-center px-6 py-16">
      <Link to="/" className="serif text-2xl">Recon</Link>
      <h1 className="mt-8 text-4xl">{title}</h1>
      <p className="mt-3 mb-8 text-muted">{subtitle}</p>
      <AuthNotice />
      {children}
    </main>
  )
}

function AuthNotice() {
  const auth = useAuth()
  if (!auth.error) return null
  return <p role="alert" className="mb-4 text-sm text-danger">{auth.error}</p>
}

function SupabaseInstructions() {
  return (
    <div className="rounded-2xl border border-line bg-card p-5 text-sm leading-relaxed">
      <p className="font-medium">Supabase Auth is selected, and this frontend does not have credentials.</p>
      <ol className="mt-3 list-decimal space-y-2 pl-5">
        <li>Create a Supabase project yourself. Do not paste a service-role key into the frontend.</li>
        <li>Set <code>AUTH_MODE=supabase</code>, <code>SUPABASE_JWKS_URL</code>, <code>JWT_ISSUER</code>, and <code>JWT_AUDIENCE=authenticated</code> on the API.</li>
        <li>Set <code>VITE_SUPABASE_URL</code> and <code>VITE_SUPABASE_ANON_KEY</code> for this app, then restart it.</li>
      </ol>
    </div>
  )
}

function GoogleButton() {
  const auth = useAuth()
  return (
    <button
      className="btn btn-secondary mt-4 w-full"
      type="button"
      onClick={() => void auth.supabase?.auth.signInWithOAuth({ provider: "google" })}
    >
      Continue with Google
    </button>
  )
}
