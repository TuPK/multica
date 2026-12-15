// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  createIssue: vi.fn(),
}));

vi.mock("@delegora/core/api", () => ({
  api: { createIssue: mocks.createIssue },
}));

import { AssignWorkDialog } from "./assign-work-dialog";

function renderDialog(onOpenChange = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
  renderWithI18n(
    <QueryClientProvider client={qc}>
      <AssignWorkDialog
        open
        onOpenChange={onOpenChange}
        wsId="ws-1"
        target={{ assignee_type: "squad", assignee_id: "sq-1" }}
        targetName="Đội Soạn Bài"
      />
    </QueryClientProvider>,
    { locale: "vi" },
  );
  return { onOpenChange };
}

describe("AssignWorkDialog", () => {
  beforeEach(() => {
    mocks.createIssue.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it("keeps submit disabled until there is text", () => {
    renderDialog();
    expect(screen.getByRole("button", { name: "Giao việc" })).toBeDisabled();

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Soạn đề" } });
    expect(screen.getByRole("button", { name: "Giao việc" })).toBeEnabled();
  });

  it("creates the work for this team and closes", async () => {
    mocks.createIssue.mockResolvedValue({ id: "i-1" });
    const { onOpenChange } = renderDialog();

    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "Soạn đề kiểm tra\nLớp 5" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Giao việc" }));

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(mocks.createIssue).toHaveBeenCalledWith({
      title: "Soạn đề kiểm tra",
      description: "Soạn đề kiểm tra\nLớp 5",
      status: "todo",
      assignee_type: "squad",
      assignee_id: "sq-1",
    });
  });

  it("keeps the text and stays open when the request fails", async () => {
    mocks.createIssue.mockRejectedValue(new Error("network"));
    const { onOpenChange } = renderDialog();

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Soạn đề" } });
    fireEvent.click(screen.getByRole("button", { name: "Giao việc" }));

    await waitFor(() => expect(mocks.createIssue).toHaveBeenCalledTimes(1));
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
    expect(screen.getByRole("textbox")).toHaveValue("Soạn đề");
  });
});
