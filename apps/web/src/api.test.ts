import { afterEach, describe, expect, it, vi } from "vitest"
import { request, setSessionRefresher } from "./api"

afterEach(() => {
  setSessionRefresher(null)
  vi.unstubAllGlobals()
})

describe("request", () => {
  it("renews an expired access token and retries the page request once", async () => {
    const tokens: string[] = []
    vi.stubGlobal("fetch", vi.fn(async (_url: string, init?: RequestInit) => {
      const header = new Headers(init?.headers).get("Authorization") ?? ""
      tokens.push(header)
      if (header === "Bearer expired") {
        return new Response(JSON.stringify({ error: { code: "unauthenticated", message: "Sign in to continue." } }), { status: 401 })
      }
      return new Response(JSON.stringify({ id: "user" }), { status: 200 })
    }))
    setSessionRefresher(async () => "fresh")

    const body = await request<{ id: string }>("/v1/me", { token: "expired" })

    expect(body.id).toBe("user")
    expect(tokens).toEqual(["Bearer expired", "Bearer fresh"])
  })
})
