// @vitest-environment node
import { describe, expect, it } from "vitest";
import { CATALOG_JOBS } from "../catalog/generated/jobs";
import { buildJobIssue, jobsFor } from "./jobs";

describe("jobsFor", () => {
  it("returns only teacher cards sorted by order", () => {
    const cards = jobsFor("teacher");
    expect(cards.map((c) => c.id)).toEqual([
      "teacher_test",
      "teacher_material",
      "teacher_parent_note",
    ]);
    expect(cards.every((c) => c.profession === "teacher")).toBe(true);
    for (let i = 1; i < cards.length; i += 1) {
      expect(cards[i]!.order).toBeGreaterThanOrEqual(cards[i - 1]!.order);
    }
  });

  it("returns only real_estate cards sorted by order", () => {
    const cards = jobsFor("real_estate");
    expect(cards.map((c) => c.id)).toEqual(["broker_listing", "broker_loan"]);
    expect(cards.every((c) => c.profession === "real_estate")).toBe(true);
  });
});

describe("buildJobIssue", () => {
  const teacherTest = CATALOG_JOBS.find((j) => j.id === "teacher_test")!;
  const teacherMaterial = CATALOG_JOBS.find((j) => j.id === "teacher_material")!;

  it("substitutes every {{key}} with trimmed values and puts default assumption under Giả định", () => {
    const built = buildJobIssue(teacherTest, "vi", {
      subject: "  Toán  ",
      grade: " 6 ",
      duration: "45 phút",
      scale: "10",
      scope: "Chương Phân số",
    });

    expect(built.title).toBe("Đề kiểm tra Toán lớp 6");
    expect(built.description).toContain("- Môn: Toán");
    expect(built.description).toContain("- Lớp: 6");
    expect(built.description).toContain("- Thời gian làm bài: 45 phút");
    expect(built.description).toContain("- Thang điểm: 10");
    expect(built.description).toContain("- Phạm vi bài: Chương Phân số");

    const defaultMatrix = teacherTest.text.vi!.fields.matrix!.default!;
    expect(built.description).toContain("Giả định");
    // The default matrix text itself contains "Giả định", so take the section
    // from the heading line, not from the first occurrence of the word.
    const lines = built.description.split("\n");
    const headingAt = lines.findIndex((line) => line.trim() === "## Giả định");
    expect(headingAt).toBeGreaterThanOrEqual(0);
    expect(lines.slice(headingAt).join("\n")).toContain(defaultMatrix);

    expect(built.title).not.toContain("{{");
    expect(built.description).not.toContain("{{");
  });

  it("includes user-provided assumption values under Giả định", () => {
    const built = buildJobIssue(teacherTest, "vi", {
      subject: "Văn",
      grade: "7",
      duration: "45 phút",
      scale: "10",
      scope: "Truyện ngắn",
      matrix: "  20% nhận biết, 80% vận dụng  ",
    });

    const assumptionSection = built.description.split("Giả định")[1] ?? "";
    expect(assumptionSection).toContain("20% nhận biết, 80% vận dụng");
    expect(built.title).not.toContain("{{");
    expect(built.description).not.toContain("{{");
  });

  it("omits Giả định section when a job has no assumption fields", () => {
    const built = buildJobIssue(teacherMaterial, "vi", {
      subject: "Lý",
      grade: "8",
      topic: "Áp suất",
    });

    expect(built.title).not.toContain("{{");
    expect(built.description).not.toContain("{{");
    expect(built.description).not.toContain("Giả định");
  });

  it("preserves $ replacement sequences and leaves no {{ even for missing values", () => {
    const built = buildJobIssue(teacherMaterial, "en", {
      subject: "Math $$1 $&",
      grade: "6",
    });

    expect(built.title).toBe("Teaching sources: Math $$1 $& grade 6, ");
    expect(built.title).not.toContain("{{");
    expect(built.description).not.toContain("{{");
  });
});
