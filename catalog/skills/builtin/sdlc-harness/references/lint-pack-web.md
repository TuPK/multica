# Lint pack: web test mistakes

Rules that catch mistakes the squad's reviewers and QA found late in earlier projects. Turn on the ones that fit the stack, in the
lint that the Quick and Done commands run. Scope each to the folder in the table, so old application code does not turn Done red. A
repository that has none of the tools below skips this file.

Every rule prints what is wrong (file and line), why the rule exists, and the fix. A lint rule you write for this file follows the same
three parts in its message.

| Rule | Catches | Scope |
| --- | --- | --- |
| `testing-library/no-node-access`, `testing-library/no-container` | A test that walks the DOM or calls `container.querySelector` instead of asking by role | test files |
| `no-restricted-syntax` on a hex colour literal | A hex colour typed into an e2e spec instead of read from a design token | `e2e/**` |
| `no-restricted-syntax` on `readFileSync` of a `.css` file | A test that matches a regular expression against CSS source | test files |
| `expectNoHorizontalOverflow(page)` | A page wider than a 390 px viewport | e2e specs, called per viewport |

ESLint flat config applies one `no-restricted-syntax` setting per file. When two blocks below match the same file, merge their `selector` lists
into one entry.

## Query the DOM by role

- **what:** `<file>:<line> reads the DOM through a node property or the render container.`
- **why:** The element can change shape without changing what the user sees, so the test breaks or, worse, passes on the wrong element.
- **fix:** Use `screen.getByRole(...)` or `getByLabelText(...)`. Add an accessible name to the component if no query finds it.

```js
import testingLibrary from "eslint-plugin-testing-library";

export default [
  {
    files: ["**/*.test.{ts,tsx}", "**/__tests__/**"],
    plugins: { "testing-library": testingLibrary },
    rules: {
      "testing-library/no-node-access": "error",
      "testing-library/no-container": "error",
    },
  },
];
```

## No hex colours in e2e specs

- **what:** `<file>:<line> holds a hex colour literal.`
- **why:** A copied colour goes stale when the theme changes and hides which token the screen should use.
- **fix:** Read the computed value from the page and compare it with the token, or assert on the token name.

```js
{
  files: ["e2e/**"],
  rules: {
    "no-restricted-syntax": [
      "error",
      {
        selector: "Literal[value=/^#[0-9a-fA-F]{3,8}$/]",
        message: "Hex colour in an e2e spec. Compare with the design token, not a copy of its value.",
      },
    ],
  },
},
```

## No regular expression on CSS source

- **what:** `<file>:<line> reads a .css file in a test.`
- **why:** A pattern on CSS text passes when the rule is dead or overridden, and fails when the file is only reformatted.
- **fix:** Render the component and assert on the computed style, or on the visible result.

```js
{
  files: ["**/*.test.{ts,tsx,js}"],
  rules: {
    "no-restricted-syntax": [
      "error",
      {
        selector: "CallExpression[callee.name='readFileSync'] Literal[value=/\\.css$/]",
        message: "A test reads CSS source. Assert on the computed style of the rendered page.",
      },
      {
        selector: "CallExpression[callee.property.name='readFileSync'] Literal[value=/\\.css$/]",
        message: "A test reads CSS source. Assert on the computed style of the rendered page.",
      },
    ],
  },
},
```

## No horizontal overflow

- **what:** the page is wider than the viewport by N pixels.
- **why:** Content that spills sideways on a phone is cut off or forces a sideways scroll, and no unit test sees it.
- **fix:** Find the element with a fixed width or unbroken text and let it wrap or shrink.

```ts
import { expect, type Page } from "@playwright/test";

export async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, "page is wider than the viewport; find the element with a fixed width or unbroken text").toBeLessThanOrEqual(0);
}
```

Call it in each e2e spec that runs at a phone width:

```ts
test("home fits a 390 px screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  await expectNoHorizontalOverflow(page);
});
```
