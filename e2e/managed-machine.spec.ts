import { expect, test } from "@playwright/test";
import { API_BASE, TestApiClient } from "./fixtures";

// Managed machine, user side: a workspace with no runtime starts a job, sees
// "Đang chuẩn bị máy làm việc" while the Fleet prepares the machine, and the job
// runs once the machine's runtime registers.
//
// Preconditions live in the stack under test, not in this spec: the
// managed_machine flag is on, the workspace's plan includes a managed machine,
// and the API's Fleet client points at a fake Fleet that answers a create with
// a node that is not yet running. The spec asks the API once and skips with the
// reason when any of them is missing. It never changes a flag or a service.
//
// The machine's own registration is simulated by inserting the runtime row the
// node would register (a runtime marked metadata.managed_node). The node's
// token flow is covered by the Go tests of the handler and the Fleet.

type EnsureProbe = { status: "running" | "preparing" | "unavailable" | "failed"; reason: string };

async function probeEnsure(token: string, workspaceId: string): Promise<EnsureProbe | { off: true }> {
  const res = await fetch(`${API_BASE}/api/managed-machine/ensure`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${token}`,
      "X-Workspace-ID": workspaceId,
    },
  });
  if (res.status === 404) return { off: true };
  if (!res.ok) throw new Error(`managed-machine/ensure answered ${res.status}`);
  return (await res.json()) as EnsureProbe;
}

test("managed machine: new workspace sees Đang chuẩn bị, then the job runs on the registered runtime", async ({
  page,
  context,
  baseURL,
}) => {
  test.setTimeout(180_000);

  const runId = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
  const email = `managed-machine-e2e-${runId}@delegora.io.vn`;
  const slug = `managed-machine-e2e-${runId}`.replace(/[^a-z0-9-]/g, "").slice(0, 40);

  const api = new TestApiClient();
  await api.login(email, "Giáo viên E2E");

  try {
    const workspace = await api.ensureWorkspace(`Managed Machine E2E ${runId}`, slug);
    await api.markUserOnboarded();

    const token = api.getToken();
    if (!token) throw new Error("TestApiClient.login did not return a token");

    const probe = await probeEnsure(token, workspace.id);
    if ("off" in probe) {
      test.skip(true, "managed_machine flag is off on this stack (POST /api/managed-machine/ensure answers 404)");
      return;
    }
    if (probe.status === "unavailable") {
      test.skip(
        true,
        `managed machine is not available on this stack (reason: ${probe.reason}); needs an entitled workspace and a fake Fleet`,
      );
      return;
    }
    if (probe.status === "failed") {
      throw new Error(`fake Fleet reported a failed node (${probe.reason})`);
    }

    await context.addCookies([{ name: "delegora-locale", value: "vi", url: baseURL ?? "http://localhost:3000" }]);
    await page.addInitScript((t) => {
      localStorage.setItem("delegora_token", t);
      localStorage.setItem("delegora:chat:isOpen", "false");
    }, token);

    // 1. No runtime yet: pick the profession and fill the job form.
    await page.goto(`/${workspace.slug}/home`, { waitUntil: "domcontentloaded" });
    await expect(page.getByText("Bạn làm nghề gì?").first()).toBeVisible({ timeout: 30_000 });
    await page.getByRole("button", { name: "Giáo viên" }).click();
    await page.getByRole("button", { name: /Ra đề kiểm tra kèm ma trận và đáp án/i }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    await dialog.getByLabel("Môn").fill("Toán");
    await dialog.getByLabel("Lớp").fill("6");
    await dialog.getByLabel("Thời gian làm bài").fill("45 phút");
    await dialog.getByLabel("Thang điểm").fill("10");
    await dialog.getByLabel("Phạm vi bài").fill("Chương Phân số");
    await dialog.getByRole("button", { name: "Bắt đầu" }).click();

    // 2. The machine is being prepared; the form waits and no task exists yet.
    await expect(dialog.getByText("Đang chuẩn bị máy làm việc")).toBeVisible({ timeout: 30_000 });

    // 3. The node registers its runtime (test-created row, no real host or key).
    const runtimeId = await api.seedRuntime(`Managed node ${runId}`);
    await api.queryDb(`UPDATE agent_runtime SET metadata = metadata || '{"managed_node": true}'::jsonb WHERE id = $1`, [
      runtimeId,
    ]);

    // 4. The form resumes by itself and the job runs.
    await expect(page).toHaveURL(new RegExp(`/${workspace.slug}/tasks/[^/]+$`), { timeout: 90_000 });
    await expect(page.getByRole("heading", { name: "Đề kiểm tra Toán lớp 6" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("Đang làm", { exact: true }).first()).toBeVisible();
  } finally {
    await api.deleteWorkspace().catch(() => undefined);
    await api.deleteAccount().catch(() => undefined);
  }
});
