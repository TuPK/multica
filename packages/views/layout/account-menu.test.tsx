import type { ReactNode } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DEFAULT_APPEARANCE, useAppearanceStore, useInstalledThemesStore } from "@delegora/core/appearance";
import { configStore } from "@delegora/core/config";
import { SIMPLE_MODE_FLAG } from "@delegora/core/feature-flags";
import { renderWithI18n } from "../test/i18n";
import { AccountMenu } from "./account-menu";

const theme = vi.hoisted(() => ({ current: "light", setTheme: vi.fn() }));
const mocks = vi.hoisted(() => ({
  updateMe: vi.fn(),
  setUser: vi.fn(),
}));
const authState = vi.hoisted(() => ({
  user: {
    id: "user-1",
    name: "Jiayuan",
    email: "jiayuan@example.com",
    avatar_url: null,
    is_platform_staff: false as boolean | undefined,
    ui_mode: "full" as "full" | "simple" | undefined,
  },
}));

vi.mock("@delegora/ui/components/common/theme-provider", () => ({
  useTheme: () => ({
    theme: theme.current,
    resolvedTheme: theme.current,
    setTheme: theme.setTheme,
  }),
}));
vi.mock("@delegora/core/auth", () => {
  return {
    useAuthStore: Object.assign(
      (selector: (s: typeof authState & { setUser: typeof mocks.setUser }) => unknown) =>
        selector({ ...authState, setUser: mocks.setUser }),
      {
        getState: () => ({ ...authState, setUser: mocks.setUser }),
      },
    ),
  };
});
vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: {
    updateMe: (...args: unknown[]) => mocks.updateMe(...args),
  },
}));
vi.mock("@delegora/core/workspace/avatar-url", () => ({ resolvePublicFileUrl: () => undefined }));
vi.mock("@delegora/ui/components/common/tooltip-hint", () => ({
  TooltipHint: ({ children }: { children: ReactNode }) => <>{children}</>,
}));
vi.mock("../navigation", () => ({
  AppLink: ({ children, href, ...props }: { children: ReactNode; href: string } & React.ComponentProps<"a">) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));
vi.mock("@delegora/core/paths", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/paths")>();
  return { ...actual, useWorkspacePaths: () => actual.paths.workspace("acme") };
});
vi.mock("../auth", () => ({ useLogout: () => vi.fn() }));
vi.mock("../common/use-language-switch", () => ({
  useLanguageSwitch: () => ({
    currentLocale: "en",
    options: [{ value: "en", label: "English" }],
    changeLanguage: vi.fn(),
  }),
}));

function openThemeMenu() {
  renderWithI18n(<AccountMenu />);
  fireEvent.click(screen.getByRole("button", { name: "Account" }));
  fireEvent.click(screen.getByRole("menuitem", { name: /Theme/ }));
}

beforeEach(() => {
  theme.current = "light";
  authState.user = {
    id: "user-1",
    name: "Jiayuan",
    email: "jiayuan@example.com",
    avatar_url: null,
    is_platform_staff: false,
    ui_mode: "full",
  };
  mocks.updateMe.mockReset();
  mocks.setUser.mockReset();
  useAppearanceStore.setState(DEFAULT_APPEARANCE);
  useInstalledThemesStore.setState({ themes: [], folders: {}, fromStore: {} });
  configStore.setState({ platformConsoleUrl: "", daemonAppUrl: "", featureFlags: {} });
});

afterEach(() => {
  theme.setTheme.mockReset();
});

describe("AccountMenu theme submenu", () => {
  it("shows the mode and the active colour theme on the Theme row", () => {
    theme.current = "dark";
    useAppearanceStore.setState({ theme: "github" });
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    expect(screen.getByRole("menuitem", { name: /Theme/ })).toHaveTextContent("Dark·GitHub");
  });

  it("truncates a long installed theme name instead of the row label", () => {
    const name = "A very long community theme name, forty!";
    useInstalledThemesStore.setState({
      themes: [{ apiVersion: 1, id: "long", name, css: "" }],
      folders: {},
      fromStore: {},
    });
    useAppearanceStore.setState({ theme: "long" });
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    const row = screen.getByRole("menuitem", { name: /Theme/ });
    expect(within(row).getByText("Theme")).toHaveClass("shrink-0");
    expect(within(row).getByText(name)).toHaveClass("truncate");
  });

  it("switches the colour theme and keeps the menu open to compare", async () => {
    openThemeMenu();

    const pop = await screen.findByRole("menuitemradio", { name: "Pop" });
    expect(screen.getByRole("menuitemradio", { name: "Blue White" })).toHaveAttribute("aria-checked", "true");
    fireEvent.click(pop);

    expect(useAppearanceStore.getState().theme).toBe("pop");
    expect(screen.getByRole("menuitemradio", { name: "Pop" })).toHaveAttribute("aria-checked", "true");
  });

  it("switches between light, dark and system and closes like before", async () => {
    openThemeMenu();

    const mode = (await screen.findByText("Mode")).closest("[role=group]") as HTMLElement;
    expect(within(mode).getByRole("menuitemradio", { name: "Light" })).toHaveAttribute("aria-checked", "true");
    fireEvent.click(within(mode).getByRole("menuitemradio", { name: "Dark" }));

    expect(theme.setTheme).toHaveBeenCalledWith("dark");
    await waitFor(() => expect(screen.queryByRole("menuitemradio", { name: "Pop" })).not.toBeInTheDocument());
  });

  it("links to the appearance settings", async () => {
    openThemeMenu();

    expect(await screen.findByRole("menuitem", { name: "Appearance settings" })).toHaveAttribute(
      "href",
      "/acme/settings?tab=appearance",
    );
  });
});

describe("AccountMenu platform console link", () => {
  it("hides the platform console item for non-staff users", () => {
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    expect(screen.queryByRole("menuitem", { name: "Platform console" })).not.toBeInTheDocument();
  });

  it("hides the platform console item when is_platform_staff is absent", () => {
    authState.user.is_platform_staff = undefined;
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    expect(screen.queryByRole("menuitem", { name: "Platform console" })).not.toBeInTheDocument();
  });

  it("shows the platform console item pointing at configured URL for platform staff", () => {
    authState.user.is_platform_staff = true;
    configStore.setState({ platformConsoleUrl: "https://platform.delegora.io.vn" });
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    const item = screen.getByRole("menuitem", { name: "Platform console" });
    expect(item).toHaveAttribute("href", "https://platform.delegora.io.vn");
    expect(item).toHaveAttribute("target", "_blank");
    expect(item).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("derives the console URL from daemonAppUrl when backend config omits it", () => {
    authState.user.is_platform_staff = true;
    configStore.setState({ daemonAppUrl: "https://app.delegora.io.vn" });
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    expect(screen.getByRole("menuitem", { name: "Platform console" })).toHaveAttribute(
      "href",
      "https://platform.delegora.io.vn",
    );
  });
});

describe("AccountMenu simple interface toggle", () => {
  it("hides the toggle when simple_mode flag is off", () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: false });
    authState.user.ui_mode = "simple";
    renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    expect(screen.queryByRole("menuitemcheckbox", { name: "Simple interface" })).not.toBeInTheDocument();
  });

  it("toggles ui_mode from full to simple and back via updateMe when flag is on", async () => {
    configStore.getState().setFeatureFlags({ [SIMPLE_MODE_FLAG]: true });
    authState.user.ui_mode = "full";
    mocks.updateMe.mockResolvedValueOnce({ ...authState.user, ui_mode: "simple" });

    const { rerender } = renderWithI18n(<AccountMenu />);
    fireEvent.click(screen.getByRole("button", { name: "Account" }));

    const item = screen.getByRole("menuitemcheckbox", { name: "Simple interface" });
    expect(item).toHaveAttribute("aria-checked", "false");
    fireEvent.click(item);

    await waitFor(() => {
      expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "simple" });
      expect(mocks.setUser).toHaveBeenCalledWith({ ...authState.user, ui_mode: "simple" });
    });

    authState.user.ui_mode = "simple";
    mocks.updateMe.mockResolvedValueOnce({ ...authState.user, ui_mode: "full" });
    rerender(<AccountMenu />);
    const toggledItem = screen.getByRole("menuitemcheckbox", { name: "Simple interface" });
    expect(toggledItem).toHaveAttribute("aria-checked", "true");
    fireEvent.click(toggledItem);

    await waitFor(() => {
      expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "full" });
      expect(mocks.setUser).toHaveBeenCalledWith({ ...authState.user, ui_mode: "full" });
    });
  });
});
