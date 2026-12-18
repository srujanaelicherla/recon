import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { createClient, type SupabaseClient } from "@supabase/supabase-js"
import { ApiError, authConfig, refreshAccessToken, request, setSessionRefresher, type Session, type User } from "./api"

const storageKey = "recon.session"

type Stored = { accessToken: string; refreshToken: string }

export type AuthValue = {
  loading: boolean
  mode: "hmac" | "supabase" | ""
  user: User | null
  accessToken: string | null
  error: string
  register: (input: { email: string; password: string; displayName: string }) => Promise<void>
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  refreshUser: () => Promise<void>
  applySession: (session: Session) => void
  supabase: SupabaseClient | null
}

const AuthContext = createContext<AuthValue | null>(null)

export function useAuth() {
  const value = useContext(AuthContext)
  if (!value) throw new Error("useAuth must be used inside AuthProvider")
  return value
}

function readStored(): Stored | null {
  try {
    const raw = sessionStorage.getItem(storageKey)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Stored
    if (!parsed.accessToken) return null
    return parsed
  } catch {
    return null
  }
}

function writeStored(value: Stored | null) {
  if (!value) sessionStorage.removeItem(storageKey)
  else sessionStorage.setItem(storageKey, JSON.stringify(value))
}

export function supabaseBrowser() {
  if (import.meta.env.VITE_SUPABASE_SERVICE_ROLE_KEY) {
    throw new Error("Do not put the Supabase service role key in frontend environment variables.")
  }
  const url = import.meta.env.VITE_SUPABASE_URL
  const anon = import.meta.env.VITE_SUPABASE_ANON_KEY
  if (!url || !anon) return null
  return createClient(url, anon)
}

export function AuthProvider({ children, initial }: { children: ReactNode; initial?: Partial<AuthValue> }) {
  const [loading, setLoading] = useState(initial ? false : true)
  const [mode, setMode] = useState<AuthValue["mode"]>(initial?.mode ?? "")
  const [user, setUser] = useState<User | null>(initial?.user ?? null)
  const [accessToken, setAccessToken] = useState<string | null>(initial?.accessToken ?? null)
  const [error, setError] = useState("")
  const supabase = useMemo(() => (initial ? null : supabaseBrowser()), [initial])
  const modeRef = useRef(mode)
  modeRef.current = mode

  function adopt(session: Session) {
    setUser(session.user)
    setAccessToken(session.access_token)
    writeStored({ accessToken: session.access_token, refreshToken: session.refresh_token })
  }

  async function refreshUser() {
    if (!accessToken) return
    setUser(await request<User>("/v1/me", { token: accessToken }))
  }

  const refreshRef = useRef<() => Promise<string | null>>(async () => null)
  refreshRef.current = async () => {
    if (modeRef.current !== "hmac") return null
    const stored = readStored()
    if (!stored?.refreshToken) return null
    try {
      const session = await request<Session>("/v1/auth/refresh", {
        body: { refresh_token: stored.refreshToken },
        skipAuthRetry: true,
      })
      adopt(session)
      return session.access_token
    } catch {
      writeStored(null)
      setUser(null)
      setAccessToken(null)
      return null
    }
  }

  useEffect(() => {
    if (initial) return
    setSessionRefresher(() => refreshRef.current())
    return () => setSessionRefresher(null)
  }, [initial])

  useEffect(() => {
    if (initial) return
    let cancelled = false
    ;(async () => {
      try {
        const config = await authConfig()
        if (cancelled) return
        modeRef.current = config.mode
        setMode(config.mode)
        if (config.mode === "supabase" && supabase) {
          const { data, error: sessionError } = await supabase.auth.getSession()
          if (sessionError) throw sessionError
          if (!data.session) return
          const me = await request<User>("/v1/me", { token: data.session.access_token })
          if (cancelled) return
          setUser(me)
          setAccessToken(data.session.access_token)
          writeStored({ accessToken: data.session.access_token, refreshToken: data.session.refresh_token })
          return
        }
        const stored = readStored()
        if (!stored) return
        try {
          const me = await request<User>("/v1/me", { token: stored.accessToken })
          if (cancelled) return
          const latest = readStored()
          setUser(me)
          setAccessToken(latest?.accessToken ?? stored.accessToken)
        } catch (err) {
          if (cancelled) return
          if (!(err instanceof ApiError) || err.status !== 401) {
            writeStored(null)
            return
          }
          const next = await refreshAccessToken()
          if (cancelled || !next) {
            writeStored(null)
            setUser(null)
            setAccessToken(null)
            return
          }
          const me = await request<User>("/v1/me", { token: next, skipAuthRetry: true })
          if (cancelled) return
          setUser(me)
          setAccessToken(next)
        }
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : "The API is unavailable.")
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [initial, supabase])

  async function register(input: { email: string; password: string; displayName: string }) {
    setError("")
    if (mode === "supabase") {
      if (!supabase) throw new Error("Supabase is not configured in this frontend.")
      const { data, error: signError } = await supabase.auth.signUp({
        email: input.email,
        password: input.password,
        options: { data: { display_name: input.displayName } },
      })
      if (signError) throw new Error(signError.message)
      if (!data.session) throw new Error("Check your email to confirm the account, then sign in.")
      const me = await request<User>("/v1/me", { token: data.session.access_token })
      setUser(me)
      setAccessToken(data.session.access_token)
      writeStored({ accessToken: data.session.access_token, refreshToken: data.session.refresh_token })
      return
    }
    adopt(await request<Session>("/v1/auth/register", {
      body: { email: input.email, password: input.password, display_name: input.displayName },
    }))
  }

  async function login(email: string, password: string) {
    setError("")
    if (mode === "supabase") {
      if (!supabase) throw new Error("Supabase is not configured in this frontend.")
      const { data, error: signError } = await supabase.auth.signInWithPassword({ email, password })
      if (signError) throw new Error(signError.message)
      if (!data.session) throw new Error("Supabase did not return a session.")
      const me = await request<User>("/v1/me", { token: data.session.access_token })
      setUser(me)
      setAccessToken(data.session.access_token)
      writeStored({ accessToken: data.session.access_token, refreshToken: data.session.refresh_token })
      return
    }
    adopt(await request<Session>("/v1/auth/login", { body: { email, password } }))
  }

  async function logout() {
    try {
      if (accessToken && mode === "hmac") await request("/v1/auth/logout", { method: "POST", token: accessToken, body: {} })
      if (mode === "supabase" && supabase) await supabase.auth.signOut()
    } finally {
      setUser(null)
      setAccessToken(null)
      writeStored(null)
    }
  }

  const value: AuthValue = {
    loading, mode, user, accessToken, error, register, login, logout, refreshUser,
    applySession: adopt, supabase,
  }
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
