import { describe, expect, it } from "vitest";
import type { CliRun, CliRunner, CliRunOptions } from "./cli";
import { signIn, signOut, type DeviceCode } from "./auth";

/** A runner that feeds `lines` to onLine, then returns `result`. */
function scripted(lines: string[], result: Partial<CliRun> = {}): { run: CliRunner; args: string[][] } {
  const args: string[][] = [];
  const run: CliRunner = async (a: string[], options?: CliRunOptions) => {
    args.push(a);
    for (const line of lines) options?.onLine?.(line);
    return { code: 0, stdout: "", stderr: "", ...result };
  };
  return { run, args };
}

const signal = () => new AbortController().signal;

describe("signIn", () => {
  it("reports the device code, then returns the signed-in account", async () => {
    const codes: DeviceCode[] = [];
    const { run, args } = scripted([
      JSON.stringify({ event: "device_code", url: "https://app.example.invalid/device?code=ABCD-EFGH", code: "ABCD-EFGH", expires_in: 900 }),
      JSON.stringify({ event: "signed_in", name: "Test User", email: "user@example.invalid" }),
    ]);

    const account = await signIn(run, (code) => codes.push(code), signal());

    expect(args).toEqual([["login", "--output", "json"]]);
    expect(codes).toEqual([
      { url: "https://app.example.invalid/device?code=ABCD-EFGH", code: "ABCD-EFGH", expiresIn: 900 },
    ]);
    expect(account).toEqual({ name: "Test User", email: "user@example.invalid" });
  });

  it("throws the CLI's error message", async () => {
    const { run } = scripted([JSON.stringify({ event: "error", message: "the sign-in code expired" })], { code: 1 });
    await expect(signIn(run, () => {}, signal())).rejects.toThrow("the sign-in code expired");
  });

  it("ignores lines that are not events", async () => {
    const codes: DeviceCode[] = [];
    const { run } = scripted([
      "some progress text",
      JSON.stringify({ event: "device_code", url: "https://x.example.invalid/device", code: "AB", expires_in: 60 }),
      JSON.stringify({ event: "signed_in", name: "A", email: "a@example.invalid" }),
    ]);
    await expect(signIn(run, (c) => codes.push(c), signal())).resolves.toMatchObject({ email: "a@example.invalid" });
    expect(codes).toHaveLength(1);
  });

  it("fails when the CLI exits without signing in", async () => {
    const { run } = scripted([], { code: 2, stderr: "no network" });
    await expect(signIn(run, () => {}, signal())).rejects.toThrow("no network");
  });

  it("fails when the sign-in is cancelled", async () => {
    const controller = new AbortController();
    const run: CliRunner = async () => {
      controller.abort();
      return { code: -1, stdout: "", stderr: "" };
    };
    await expect(signIn(run, () => {}, controller.signal)).rejects.toThrow("cancelled");
  });
});

describe("signOut", () => {
  it("runs the logout command and reports success", async () => {
    const { run, args } = scripted([]);
    await expect(signOut(run)).resolves.toBe(true);
    expect(args).toEqual([["auth", "logout"]]);
  });
});
