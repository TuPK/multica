import { describe, expect, it } from "vitest";
import { linuxAutostartEntry, linuxAutostartPath } from "./login-item";

describe("linux start at login", () => {
  it("writes the entry under ~/.config/autostart", () => {
    expect(linuxAutostartPath("/home/Nguyễn Văn A")).toBe("/home/Nguyễn Văn A/.config/autostart/delegora-connect.desktop");
  });

  it("quotes the executable path, including spaces and non-ASCII letters", () => {
    const entry = linuxAutostartEntry("/opt/Delegora Connect/delegora-connect");
    expect(entry).toContain('Exec="/opt/Delegora Connect/delegora-connect" --hidden');
    expect(entry).toContain("Type=Application");
  });

  it("escapes quotes and dollar signs in the path", () => {
    const entry = linuxAutostartEntry('/opt/a"b$c/run');
    expect(entry).toContain('Exec="/opt/a\\"b\\$c/run" --hidden');
  });
});
