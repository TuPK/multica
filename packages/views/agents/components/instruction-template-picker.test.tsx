// @vitest-environment jsdom

import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AGENT_INSTRUCTION_TEMPLATES } from "@delegora/core/agents";
import { renderWithI18n } from "../../test/i18n";
import { InstructionTemplatePicker } from "./instruction-template-picker";

const fullstack = AGENT_INSTRUCTION_TEMPLATES.find(
  (template) => template.id === "fullstack_developer",
);

async function openMenu() {
  await userEvent
    .setup()
    .click(screen.getByRole("button", { name: "Use a template" }));
  await userEvent
    .setup()
    .click(
      await screen.findByRole("menuitem", { name: /Full Stack Developer/ }),
    );
}

describe("InstructionTemplatePicker", () => {
  afterEach(cleanup);

  it("lists every template with its translated name", async () => {
    renderWithI18n(
      <InstructionTemplatePicker currentInstructions="" onSelect={vi.fn()} />,
    );

    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "Use a template" }));

    const standalone = AGENT_INSTRUCTION_TEMPLATES.filter(
      (template) => !template.id.startsWith("kv_"),
    );
    expect(await screen.findAllByRole("menuitem")).toHaveLength(
      standalone.length,
    );
    expect(
      screen.getByRole("menuitem", { name: /Security Reviewer/ }),
    ).toBeInTheDocument();
  });

  it("does not offer the Kit Viet role templates, which need skills a standalone agent lacks", async () => {
    renderWithI18n(
      <InstructionTemplatePicker currentInstructions="" onSelect={vi.fn()} />,
    );

    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "Use a template" }));

    const kitviet = AGENT_INSTRUCTION_TEMPLATES.filter((template) =>
      template.id.startsWith("kv_"),
    );
    expect(kitviet.length).toBeGreaterThan(0);
    const items = await screen.findAllByRole("menuitem");
    expect(items.some((item) => /^Kit Viet /.test(item.textContent ?? ""))).toBe(false);
    expect(items).toHaveLength(AGENT_INSTRUCTION_TEMPLATES.length - kitviet.length);
  });

  it("fills empty instructions straight from the template", async () => {
    const onSelect = vi.fn();
    renderWithI18n(
      <InstructionTemplatePicker currentInstructions="" onSelect={onSelect} />,
    );

    await openMenu();

    expect(onSelect).toHaveBeenCalledWith(fullstack?.instructions);
  });

  it("asks before replacing instructions the user already wrote", async () => {
    const onSelect = vi.fn();
    renderWithI18n(
      <InstructionTemplatePicker
        currentInstructions="Keep my rules"
        onSelect={onSelect}
      />,
    );

    await openMenu();

    expect(onSelect).not.toHaveBeenCalled();
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "Replace" }));
    expect(onSelect).toHaveBeenCalledWith(fullstack?.instructions);
  });

  it("keeps existing instructions when the replacement is declined", async () => {
    const onSelect = vi.fn();
    renderWithI18n(
      <InstructionTemplatePicker
        currentInstructions="Keep my rules"
        onSelect={onSelect}
      />,
    );

    await openMenu();
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "Keep mine" }));

    expect(onSelect).not.toHaveBeenCalled();
  });
});
