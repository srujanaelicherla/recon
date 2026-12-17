import { render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { describe, expect, it } from "vitest"
import { AppRoutes } from "./App"
import { AuthProvider } from "./auth"
import { Landing } from "./pages/Landing"

describe("public shell", () => {
  it("describes the product without fake financial figures", () => {
    render(
      <MemoryRouter>
        <Landing />
      </MemoryRouter>,
    )
    expect(screen.getByRole("heading", { name: "Know where every payment went." })).toBeInTheDocument()
    expect(screen.queryByText(/₹/)).not.toBeInTheDocument()
    expect(document.body.textContent).not.toMatch(/98%|trusted by|SOC 2/i)
  })

  it("sends an anonymous visitor from the app to sign in", () => {
    render(
      <MemoryRouter initialEntries={["/app"]}>
        <AuthProvider initial={{ loading: false, mode: "hmac", user: null, accessToken: null }}>
          <AppRoutes />
        </AuthProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole("heading", { name: "Sign in" })).toBeInTheDocument()
  })
})
