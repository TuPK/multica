// @vitest-environment jsdom
import { beforeEach, describe, it, expect, vi, afterEach } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { Layout } from "./Layout";
import { getLanguage, setLanguage } from "../i18n";
import { setTheme } from "../theme";
import { PageHeader } from "./PageHeader";

function renderLayout() {
  return render(
    <Layout
      currentScreen="overview"
      onNavigate={vi.fn()}
      user={{ user_id: "u-admin", email: "admin@example.com", role: "system_admin" }}
      onLogout={vi.fn()}
    >
      <PageHeader title="Content" />
    </Layout>,
  );
}

describe("header language and theme switches", () => {
  beforeEach(() => {
    // These tests start from the product default; the suite opens in English.
    setLanguage("vi");
  });

  afterEach(() => {
    // The test setup opens the console in English; restore that for the other tests.
    setLanguage("en");
    setTheme("blue-white");
    window.localStorage.clear();
  });

  it("starts in Vietnamese on the blue-white palette", async () => {
    // With no stored choice the product default applies. The language is read when
    // the i18n module loads, so load a fresh module graph after clearing storage.
    window.localStorage.clear();
    vi.resetModules();
    const [layout, pageHeader, i18n, theme] = await Promise.all([
      import("./Layout"),
      import("./PageHeader"),
      import("../i18n"),
      import("../theme"),
    ]);
    theme.initTheme();
    render(
      <layout.Layout currentScreen="overview" onNavigate={vi.fn()} user={{ user_id: "u-admin", email: "admin@example.com", role: "system_admin" }} onLogout={vi.fn()}>
        <pageHeader.PageHeader title="Content" />
      </layout.Layout>,
    );

    expect(i18n.getLanguage()).toBe("vi");
    expect(document.documentElement.dataset.theme).toBe("blue-white");
    expect(screen.getByRole("radio", { name: "VI" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByRole("button", { name: "Đăng xuất" })).toBeInTheDocument();
  });

  it("switches the interface to English and remembers the choice", () => {
    renderLayout();

    fireEvent.click(screen.getByRole("radio", { name: "EN" }));

    expect(getLanguage()).toBe("en");
    expect(screen.getByRole("radio", { name: "EN" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByRole("button", { name: "Sign out" })).toBeInTheDocument();
    expect(window.localStorage.getItem("platform-console.language")).toBe("en");
  });

  it("applies the selected theme to the root element and remembers it", () => {
    renderLayout();

    const theme = screen.getByRole("radiogroup", { name: "Giao diện" });
    fireEvent.click(within(theme).getByRole("radio", { name: "Tối" }));

    expect(within(theme).getByRole("radio", { name: "Tối" })).toHaveAttribute("aria-checked", "true");
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(window.localStorage.getItem("platform-console.theme")).toBe("dark");
  });
});
