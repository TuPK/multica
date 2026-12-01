import "@testing-library/jest-dom/vitest";
import { configure } from "@testing-library/react";
import "@delegora/vitest-setup/web-storage";
import { afterAll, expect, vi } from "vitest";

// input-otp schedules short state updates (10 ms and 50 ms) that it does not
// clear on unmount. A file whose last test mounts it would fire them after jsdom
// is torn down, so give pending timers a chance to run before teardown.
afterAll(async () => {
  await new Promise((resolve) => setTimeout(resolve, 60));
});

// Row actions render as inline buttons while the sidebar is collapsed and as a
// "..." menu while it is expanded. Screen tests address the buttons directly,
// so they run collapsed; RowActions.test switches to the expanded menu.
vi.mock("../components/sidebar-state", () => ({
  SidebarCollapsedProvider: ({ children }: { children: unknown }) => children,
  useSidebarCollapsed: vi.fn(() => true),
}));

configure({ asyncUtilTimeout: 5_000 });

// The console opens in Vietnamese by default (DEFAULT_LANGUAGE). The screen tests
// assert the English text, so they start in English. A test that needs Vietnamese
// sets it with setLanguage("vi").
globalThis.localStorage?.setItem("platform-console.language", "en");

// Astryx controls mark a disabled button with aria-disabled and keep it focusable,
// so jest-dom's toBeDisabled (native disabled only) does not see them.
expect.extend({
  toBeDisabledControl(received: Element) {
    const disabled =
      received.hasAttribute("disabled") || received.getAttribute("aria-disabled") === "true";
    return {
      pass: disabled,
      message: () =>
        `expected ${received.outerHTML.slice(0, 120)} to be disabled (native or aria-disabled)`,
    };
  },
});

declare module "vitest" {
  interface Assertion<T = any> {
    toBeDisabledControl(): void;
  }
  interface AsymmetricMatchersContaining {
    toBeDisabledControl(): void;
  }
}

// jsdom lacks these browser APIs, which Base UI dialogs and selects use. Pure
// logic suites opt out of jsdom with `// @vitest-environment node` and share
// this file, so there is no DOM to patch there.
if (typeof window !== "undefined") {
  // jsdom has no layout, so elementFromPoint cannot hit-test. Astryx menus and
  // selectors resolve the row under a pointer with it on pointer-up, so a null
  // answer would drop every pick. Answer with the element the pointer last
  // touched, which is where user-event dispatched the press.
  let lastPointerTarget: Element | null = null;
  for (const type of ["pointerdown", "pointermove", "pointerup"]) {
    window.addEventListener(
      type,
      (event) => {
        if (event.target instanceof Element) lastPointerTarget = event.target;
      },
      true,
    );
  }
  if (typeof document.elementFromPoint !== "function") {
    document.elementFromPoint = () => lastPointerTarget;
  }

  if (typeof window.matchMedia !== "function") {
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        onchange: null,
        addListener: () => {},
        removeListener: () => {},
        addEventListener: () => {},
        removeEventListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList;
  }

  if (typeof globalThis.ResizeObserver === "undefined") {
    globalThis.ResizeObserver = class ResizeObserver {
      private callback: ResizeObserverCallback;
      constructor(callback: ResizeObserverCallback) {
        this.callback = callback;
      }
      observe(target: Element) {
        const rect = {
          x: 0,
          y: 0,
          width: 640,
          height: 240,
          top: 0,
          right: 640,
          bottom: 240,
          left: 0,
          toJSON: () => ({}),
        } as DOMRectReadOnly;
        this.callback(
          [
            {
              target,
              contentRect: rect,
              borderBoxSize: [],
              contentBoxSize: [],
              devicePixelContentBoxSize: [],
            } as ResizeObserverEntry,
          ],
          this as unknown as globalThis.ResizeObserver,
        );
      }
      unobserve() {}
      disconnect() {}
    } as unknown as typeof ResizeObserver;
  }

  if (typeof Element.prototype.scrollIntoView !== "function") {
    Element.prototype.scrollIntoView = () => {};
  }

  // jsdom lacks native <dialog> showModal/close used by Astryx MobileNav.
  if (typeof HTMLDialogElement !== "undefined") {
    if (typeof HTMLDialogElement.prototype.showModal !== "function") {
      HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
        this.setAttribute("open", "");
      };
    }
    if (typeof HTMLDialogElement.prototype.close !== "function") {
      HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
        this.removeAttribute("open");
      };
    }
  }
}
