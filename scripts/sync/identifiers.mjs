// The fork renamed its identifiers (docs/fork-branding.md) while upstream kept
// `multica`. Merging upstream as it is would bring in imports that do not build
// and environment variables nothing sets, and would conflict wherever a renamed
// name sits next to an upstream change. So both the merge base and the upstream
// commit are translated to the fork's names first, then merged three ways.
import { execFileSync } from "node:child_process";

// History, legal text and this tooling keep upstream's spelling.
const UNTRANSLATED = /^(server\/migrations\/|docs\/engineering\/|docs\/specs\/|scripts\/sync\/|LICENSE$|NOTICE$)/;

// Names that exist outside the repository or already hold data.
const KEEP = /(TuPK\/multica(?![A-Za-z])|ghcr\.io\/multica-ai\/charts\/multica|multica-ai(?:\/tap\/multica|\/multica-cli|\/multica)?|multica_user_id|multica-api\.copilothub\.ai|multica-sealed|multica_pgdata|multica_(?:[a-z]+_)*test|Copyright[^\n]*Multica[^\n]*)/g;

export function translate(text) {
  const held = [];
  return text
    .replace(/github\.com\/multica-ai\/multica\/(server|platform-management)/g, "github.com/TuPK/multica/$1")
    .replace(KEEP, (name) => `\0${held.push(name) - 1}\0`)
    .replaceAll("multica.ai", "delegora.io.vn")
    .replaceAll("MULTICA", "DELEGORA")
    .replaceAll("Multica", "Delegora")
    .replaceAll("multica", "delegora")
    .replace(/\0(\d+)\0/g, (_, i) => held[Number(i)]);
}

export const translatePath = (path) => (UNTRANSLATED.test(path) ? path : translate(path));

const run = (root, args, input) => execFileSync("git", args, { cwd: root, input, maxBuffer: 1 << 30, stdio: ["pipe", "pipe", "pipe"] });

/** Returns a throwaway commit whose tree is `ref`'s tree in the fork's names. */
export function translateCommit(root, ref) {
  const sha = run(root, ["rev-parse", `${ref}^{commit}`]).toString().trim();
  const files = run(root, ["ls-tree", "-r", "-z", "--full-tree", sha]).toString("utf8").split("\0").filter(Boolean).map((record) => {
    const [meta, path] = record.split("\t");
    const [mode, type, oid] = meta.split(" ");
    return { mode, type, oid, path };
  }).filter((f) => f.type === "blob");

  const batch = run(root, ["cat-file", "--batch"], files.map((f) => `${f.oid}\n`).join(""));
  const deletes = [];
  const writes = [];
  let at = 0;
  for (const file of files) {
    const eol = batch.indexOf(10, at);
    const size = Number(batch.toString("latin1", at, eol).split(" ")[2]);
    const content = batch.subarray(eol + 1, eol + 1 + size);
    at = eol + 2 + size;

    const path = translatePath(file.path);
    let next = content;
    if (!UNTRANSLATED.test(file.path) && file.mode !== "120000" && !content.includes(0)) {
      // latin1 keeps every byte; the names being replaced are ASCII.
      const text = content.toString("latin1");
      const translated = translate(text);
      if (translated !== text) next = Buffer.from(translated, "latin1");
    }
    if (path === file.path && next === content) continue;
    if (path !== file.path) deletes.push(file.path);
    writes.push({ mode: file.mode, path, content: next });
  }

  const target = `refs/sync/translated/${sha}`;
  const quote = (path) => JSON.stringify(Buffer.from(path, "utf8").toString("latin1")).replaceAll("\\\\", "\\");
  const name = (path) => (/^"|\n/.test(path) ? quote(path) : path);
  const message = `translated ${sha}`;
  const chunks = [`commit ${target}\ncommitter sync <sync@localhost> 0 +0000\ndata ${message.length}\n${message}\nfrom ${sha}\n`];
  for (const path of deletes) chunks.push(`D ${name(path)}\n`);
  for (const w of writes) chunks.push(`M ${w.mode} inline ${name(w.path)}\ndata ${w.content.length}\n`, w.content, "\n");
  run(root, ["fast-import", "--quiet", "--force"], Buffer.concat(chunks.map((c) => (typeof c === "string" ? Buffer.from(c, "utf8") : c))));
  return run(root, ["rev-parse", target]).toString().trim();
}
