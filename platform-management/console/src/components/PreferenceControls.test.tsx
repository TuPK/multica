// @vitest-environment jsdom
import { describe, it, expect, vi, afterEach } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { Layout } from "./Layout";
import { getLanguage, setLanguage } from "../i18n";
import { initTheme, setTheme } from "../theme";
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
  afterEach(() => {
    setLanguage("vi");
    setTheme("blue-white");
    window.localStorage.clear();
  });

  it("starts in Vietnamese on the blue-white palette", () => {
    initTheme();
    renderLayout();

    expect(getLanguage()).toBe("vi");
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
