import { describe, expect, it } from "vitest"
import { formatMoney, formatScaled, lineTotal, parseScaled } from "./money"

describe("money", () => {
  it("prices the worked GST line in integers", () => {
    expect(parseScaled("1.5", 6)).toBe(1_500_000)
    expect(parseScaled("100", 2)).toBe(10_000)
    expect(parseScaled("18", 2)).toBe(1_800)
    expect(lineTotal(1_500_000, 10_000, 0, 1_800)).toBe(17_700)
    expect(formatMoney(17_700)).toBe("₹177.00")
    expect(formatMoney(1_500_000)).toBe("₹15,000.00")
  })

  it("rounds a half minor unit away from zero", () => {
    expect(lineTotal(1_000_000, 1, 0, 5_000)).toBe(2)
  })

  it("rejects extra decimal places", () => {
    expect(parseScaled("1.555", 2)).toBeNull()
    expect(formatScaled(1_500_000, 6)).toBe("1.5")
  })
})
