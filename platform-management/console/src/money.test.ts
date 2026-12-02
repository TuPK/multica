import { describe, expect, it } from "vitest";
import { currencyExponent, formatMinorAmount, parseMinorAmount } from "./money";

describe("formatMinorAmount", () => {
  it("uses 0 digits for vnd and 2 for usd and cad", () => {
    expect(currencyExponent("vnd")).toBe(0);
    expect(currencyExponent("usd")).toBe(2);
    expect(currencyExponent("cad")).toBe(2);
    expect(formatMinorAmount(1500, "vnd")).toMatch(/^1\D500 VND$/);
    expect(formatMinorAmount(1234, "usd")).toMatch(/^12\D34 USD$/);
  });

  it("uses 2 digits for an unknown code and prints the integer alone for an empty code", () => {
    expect(formatMinorAmount(1234, "xyz")).toMatch(/^12\D34 XYZ$/);
    expect(formatMinorAmount(5, "")).toBe("5");
  });
});

describe("parseMinorAmount", () => {
  it("reads whole units for vnd and fraction digits for usd", () => {
    expect(parseMinorAmount("149000", "vnd")).toBe(149000);
    expect(parseMinorAmount(" 12.5 ", "usd")).toBe(1250);
    expect(parseMinorAmount("12,05", "USD")).toBe(1205);
    expect(parseMinorAmount("7", "usd")).toBe(700);
  });

  it("rejects empty, zero, signed, grouped, over-precise and unsafe values", () => {
    for (const bad of ["", "  ", "0", "0.00", "-5", "+5", "1,000,000", "1 000", "abc", "1e3", "12.345"]) {
      expect(parseMinorAmount(bad, "usd"), bad).toBeNull();
    }
    expect(parseMinorAmount("1000.5", "vnd")).toBeNull();
    expect(parseMinorAmount("99999999999999999999", "vnd")).toBeNull();
  });
});
