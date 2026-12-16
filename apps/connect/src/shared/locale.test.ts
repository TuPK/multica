import { describe, expect, it } from "vitest";
import { DEFAULT_LOCALE, format, pickLocale } from "./locale";

describe("pickLocale", () => {
  it("uses the language and region the system reports", () => {
    expect(pickLocale("vi-VN")).toBe("vi");
    expect(pickLocale("en_US")).toBe("en");
    expect(pickLocale("ko-KR")).toBe("ko");
    expect(pickLocale("pt")).toBe("pt-BR");
    expect(pickLocale("pt-PT")).toBe("pt-BR");
  });

  it("separates Simplified and Traditional Chinese", () => {
    expect(pickLocale("zh-CN")).toBe("zh-Hans");
    expect(pickLocale("zh-Hans")).toBe("zh-Hans");
    expect(pickLocale("zh-TW")).toBe("zh-Hant");
    expect(pickLocale("zh-HK")).toBe("zh-Hant");
  });

  it("falls back to the default locale for an unsupported language", () => {
    expect(pickLocale("sw-KE")).toBe(DEFAULT_LOCALE);
    expect(pickLocale("")).toBe(DEFAULT_LOCALE);
  });
});

describe("format", () => {
  it("fills in named values and keeps unknown placeholders", () => {
    expect(format("Xin chào {name}, mã {code}", { name: "A", code: "X1" })).toBe("Xin chào A, mã X1");
    expect(format("Còn {days} ngày {missing}", { days: 3 })).toBe("Còn 3 ngày {missing}");
  });
});
