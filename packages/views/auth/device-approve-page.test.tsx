import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement, ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@delegora/core/i18n/react";
import { ApiError } from "@delegora/core/api";
import enAuth from "../locales/en/auth.json";
import enCommon from "../locales/en/common.json";
import { DeviceApprovePage } from "./device-approve-page";

const TEST_RESOURCES = {
  en: { common: enCommon, auth: enAuth },
};

const mockApprove = vi.hoisted(() => vi.fn());

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: {
    approveCliDeviceLogin: mockApprove,
  },
}));

function renderPage(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  });
  return render(ui, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>
        <I18nProvider locale="en" resources={TEST_RESOURCES}>
          {children}
        </I18nProvider>
      </QueryClientProvider>
    ),
  });
}

describe("DeviceApprovePage", () => {
  beforeEach(() => {
    mockApprove.mockReset();
  });

  it("approves the typed code and shows the done state", async () => {
    mockApprove.mockResolvedValue(undefined);
    renderPage(<DeviceApprovePage email="person@example.com" />);

    const input = screen.getByLabelText(enAuth.device.code_label);
    await userEvent.type(input, "BCDF-GHJK");
    await userEvent.click(screen.getByRole("button", { name: enAuth.device.approve }));

    await waitFor(() =>
      expect(screen.getByText(enAuth.device.done_title)).toBeInTheDocument(),
    );
    expect(mockApprove).toHaveBeenCalledWith("BCDF-GHJK");
  });

  it("fills the code from the URL and does not approve until submitted", async () => {
    renderPage(<DeviceApprovePage email="person@example.com" initialCode="BCDFGHJK" />);

    expect(screen.getByLabelText(enAuth.device.code_label)).toHaveValue("BCDFGHJK");
    expect(mockApprove).not.toHaveBeenCalled();
  });

  it("explains an unknown or expired code", async () => {
    mockApprove.mockRejectedValue(new ApiError("not found", 404, "Not Found"));
    renderPage(<DeviceApprovePage email="person@example.com" initialCode="BCDFGHJK" />);

    await userEvent.click(screen.getByRole("button", { name: enAuth.device.approve }));

    expect(await screen.findByRole("alert")).toHaveTextContent(enAuth.device.error_not_found);
  });

  it("shows the generic message for other failures", async () => {
    mockApprove.mockRejectedValue(new ApiError("boom", 500, "Server Error"));
    renderPage(<DeviceApprovePage email="person@example.com" initialCode="BCDFGHJK" />);

    await userEvent.click(screen.getByRole("button", { name: enAuth.device.approve }));

    expect(await screen.findByRole("alert")).toHaveTextContent(enAuth.device.error_generic);
  });
});
