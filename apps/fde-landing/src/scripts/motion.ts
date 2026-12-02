// Scroll reveal, staggered entrances and number count-up for the FDE landing page.
// The CSS in motion.css hides revealed elements only while <html> has the `js` class,
// which the head script in Base.astro adds unless the visitor prefers reduced motion.

const STAGGER_MS = 110;
const MAX_STEPS = 6;
const COUNT_MS = 1400;

// Sections and cards that fade in as they scroll into view.
const REVEAL_SELECTORS = [
  ".head",
  ".photo",
  ".jc",
  ".chart",
  ".fn",
  ".arr",
  ".step",
  ".tile",
  ".sk",
  ".au",
  ".stat",
  ".cta .mono",
  ".cta h2",
  ".cta .btns",
  ".foot",
];

if (document.documentElement.classList.contains("js")) {
  const reveals: HTMLElement[] = [];
  for (const selector of REVEAL_SELECTORS) {
    // The index among matching siblings sets the stagger delay, so a row of cards
    // arrives left to right.
    const seen = new Map<Element, number>();
    for (const el of document.querySelectorAll<HTMLElement>(selector)) {
      const parent = el.parentElement ?? el;
      const index = seen.get(parent) ?? 0;
      seen.set(parent, index + 1);
      el.classList.add("reveal");
      el.style.setProperty("--d", `${Math.min(index, MAX_STEPS) * STAGGER_MS}ms`);
      reveals.push(el);
    }
  }

  // Formats a count in the page's own style: "4,6x", "1.450" and "−51%" keep their
  // decimal comma, thousands dot, minus sign and suffix.
  function countUp(el: HTMLElement | null): void {
    if (!el) return;
    const match = (el.textContent ?? "").match(/^([−-]?)([\d.,]+)(\D*)$/);
    if (!match) return;
    const [, sign, digits, suffix] = match;
    let target: number;
    let decimals = 0;
    if (digits.includes(",")) {
      decimals = digits.split(",")[1].length;
      target = Number(digits.replace(/\./g, "").replace(",", "."));
    } else {
      target = Number(digits.replace(/\./g, ""));
    }
    if (!Number.isFinite(target)) return;

    const format = (n: number) =>
      `${sign}${n.toLocaleString("vi-VN", { minimumFractionDigits: decimals, maximumFractionDigits: decimals })}${suffix}`;
    el.textContent = format(0);
    const start = performance.now();
    const frame = (now: number) => {
      const t = Math.min((now - start) / COUNT_MS, 1);
      el.textContent = format(target * (1 - Math.pow(1 - t, 3)));
      if (t < 1) requestAnimationFrame(frame);
    };
    requestAnimationFrame(frame);
  }

  const observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        const el = entry.target as HTMLElement;
        el.classList.add("in");
        if (el.classList.contains("stat")) countUp(el.querySelector<HTMLElement>(".num"));
        observer.unobserve(el);
      }
    },
    { threshold: 0.15, rootMargin: "0px 0px -8% 0px" },
  );
  for (const el of reveals) observer.observe(el);
}
