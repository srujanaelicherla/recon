import type { ReactNode } from "react"
import { Navigate, Route, Routes } from "react-router-dom"
import { useAuth } from "./auth"
import { Landing } from "./pages/Landing"
import { LoginPage, SignupPage } from "./pages/AuthForms"
import { PublicInvoicePage } from "./pages/PublicInvoice"
import { WorkspaceApp } from "./pages/WorkspaceApp"
import { SkeletonHandoff } from "./motion"

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/" element={<Landing />} />
      <Route path="/login" element={<LoginPage />} />
      <Route path="/signup" element={<SignupPage />} />
      <Route path="/i/:token" element={<PublicInvoicePage />} />
      <Route path="/app/*" element={<Protected><WorkspaceApp /></Protected>} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

function Protected({ children }: { children: ReactNode }) {
  const auth = useAuth()
  if (auth.loading) return <main className="stage"><SkeletonHandoff ready={false} lines={5}><span /></SkeletonHandoff></main>
  if (!auth.user) return <Navigate to="/login" replace />
  return children
}
