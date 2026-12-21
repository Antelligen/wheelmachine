// Makes what the server keeps for Code Mode, from this library's source:
//   codemode_index.json   the typed calls `search_api` finds, each with its signature and its one line of words;
//   codemode_runtime.mjs  this library bundled into one file, with the harness that runs a program (scripts/runner.mjs).
// Run from this folder after changing a call or a type, with the folder to make them in:  node scripts/code-mode.mjs <folder>
// The server's test fails while its copies differ from what this makes.

import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, posix, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "..");
const spec = JSON.parse(readFileSync(join(here, "code-api.json"), "utf8"));

// ---- the sources the index and the bundle are made of: their digest says whether the server's copies are old
export function sourceFiles() {
  const out = [];
  const walk = (dir) => {
    for (const name of readdirSync(join(root, dir)).sort()) {
      const rel = `${dir}/${name}`;
      if (statSync(join(root, rel)).isDirectory()) walk(rel);
      else if (name.endsWith(".ts")) out.push(rel);
    }
  };
  walk("src");
  out.push("scripts/code-api.json", "scripts/runner.mjs", "scripts/code-mode.mjs");
  return out;
}
export function sourceDigest() {
  const h = createHash("sha256");
  for (const f of sourceFiles()) h.update(f + "\0").update(readFileSync(join(root, f))).update("\0");
  return h.digest("hex");
}

// ---- the index
function matching(text, open) {
  let depth = 0;
  for (let i = open; i < text.length; i++) {
    const c = text[i];
    if (c === "{") depth++;
    else if (c === "}" && --depth === 0) return i;
  }
  return -1;
}
function classBody(text, name) {
  const at = text.search(new RegExp(`export class ${name}\\b`));
  if (at < 0) throw new Error(`no class ${name}`);
  const open = text.indexOf("{", at);
  return text.slice(open + 1, matching(text, open));
}
function oneLine(doc) {
  const text = doc.split("\n").map((l) => l.replace(/^\s*\*\s?/, "")).join(" ").replace(/\s+/g, " ").trim();
  const cut = text.search(/(?<=[.!?])\s/);
  const first = cut < 0 ? text : text.slice(0, cut);
  return first.length > 220 ? first.slice(0, 217) + "..." : first;
}
function params(raw) {
  // split at top-level commas, drop `options`, make a default into an optional
  const parts = [];
  let depth = 0, cur = "";
  for (const c of raw) {
    if ("<({[".includes(c)) depth++;
    if (">)}]".includes(c)) depth--;
    if (c === "," && depth === 0) { parts.push(cur); cur = ""; } else cur += c;
  }
  if (cur.trim()) parts.push(cur);
  return parts.map((p) => p.trim()).filter((p) => !/^options\b/.test(p)).map((p) => {
    const d = p.match(/^([A-Za-z_]+)\s*(\?)?\s*:\s*([\s\S]+?)\s*=\s*[\s\S]+$/);
    return d ? `${d[1]}?: ${d[3]}` : p;
  }).join(", ");
}
function balanced(text, open, a, z) {
  let depth = 0;
  for (let i = open; i < text.length; i++) {
    if (text[i] === a) depth++;
    else if (text[i] === z && --depth === 0) return i;
  }
  return -1;
}
function calls() {
  const found = [];
  for (const ns of spec.namespaces) {
    const body = classBody(readFileSync(join(root, ns.file), "utf8"), ns.class);
    const re = /\/\*\*([\s\S]*?)\*\/\s*(?:async\s+)?([a-zA-Z_][A-Za-z0-9_]*)\(/g;
    for (let m; (m = re.exec(body)); ) {
      const [, doc, name] = m;
      if (/@internal/.test(doc) || name === "constructor") continue;
      if (ns.keep && !ns.keep.includes(name)) continue;
      const open = m.index + m[0].length - 1;
      const close = balanced(body, open, "(", ")");
      const args = body.slice(open + 1, close);
      let end = close + 1;
      let depth = 0;
      for (; end < body.length; end++) {
        const c = body[end];
        if ((c === "{" || c === ";") && depth === 0) break;
        if ("<({[".includes(c)) depth++;
        else if (">)}]".includes(c)) depth--;
      }
      const ret = body.slice(close + 1, end).replace(/^\s*:\s*/, "").trim();
      if (ret === "") continue;
      // (each call's answer told by its type alone, as every other call's is: a union, a name with a digit and one generic inside
      // it alike - `WithResponse<Database | MachineRequest>` is told as `Database | MachineRequest`)
      const returns = ret.replace(/WithResponse<((?:[^<>]|<[^<>]*>)+)>/g, "$1");
      // an overloaded call is told once, by its first form
      if (found.some((f) => f.call === `${ns.path}.${name}`)) continue;
      found.push({ ns: ns.path, name, call: `${ns.path}.${name}`, sig: `${name}(${params(args)}): ${returns}`, doc: oneLine(doc) });
    }
  }
  return found;
}
function typeTable() {
  const table = {};
  for (const f of spec.typeFiles) {
    const text = readFileSync(join(root, f), "utf8");
    const re = /export (interface|type) ([A-Za-z0-9_]+)(<[^>]*>)?/g;
    for (let m; (m = re.exec(text)); ) {
      let end;
      if (m[1] === "interface") end = matching(text, text.indexOf("{", m.index)) + 1;
      else { end = text.indexOf(";\n", m.index); const brace = text.indexOf("{", m.index); if (brace > 0 && brace < end) end = matching(text, brace) + 1; }
      let decl = text.slice(m.index + 7, end);
      decl = decl.replace(/\/\*\*[\s\S]*?\*\//g, "").replace(/\/\/[^\n]*/g, "").replace(/\s*\n\s*/g, " ").replace(/\s+/g, " ").trim();
      table[m[2]] = decl;
    }
  }
  return table;
}
export function makeIndex() {
  const entries = calls();
  const types = typeTable();
  const used = new Set();
  const wanted = (s) => [...s.matchAll(/[A-Z][A-Za-z0-9_]+/g)].map((m) => m[0]).filter((n) => types[n]);
  const queue = entries.flatMap((e) => wanted(e.sig));
  while (queue.length) {
    const n = queue.pop();
    if (used.has(n)) continue;
    used.add(n);
    queue.push(...wanted(types[n]));
  }
  const kept = {};
  for (const n of [...used].sort()) kept[n] = types[n];
  return {
    source_sha256: sourceDigest(),
    namespaces: spec.namespaces.map((n) => ({ path: n.path, doc: n.doc })),
    calls: entries,
    types: kept,
  };
}

// ---- the bundle: every module of dist/ as a function, run when first asked for, then the harness
function bundle() {
  const dist = join(root, "dist");
  const files = [];
  const walk = (dir, prefix) => {
    for (const name of readdirSync(dir).sort()) {
      const p = join(dir, name);
      if (statSync(p).isDirectory()) walk(p, prefix + name + "/");
      else if (name.endsWith(".js")) files.push([prefix + name.slice(0, -3), p]);
    }
  };
  walk(dist, "");
  // (module names are kept with forward slashes whatever computer this is made on, so the file is the same everywhere)
  const resolveName = (from, spec) => posix.join(posix.dirname(from), spec.replace(/\.js$/, "")).replace(/^\.\//, "");
  let out = "// Wheelmachine's library and Code Mode's harness, in one file. Made by scripts/code-mode.mjs: never edited by hand.\n";
  out += "const __defs = {}; const __done = {};\nfunction __m(n) { if (!__done[n]) { const e = {}; __done[n] = e; __defs[n](e); } return __done[n]; }\n";
  for (const [name, path] of files) {
    let src = readFileSync(path, "utf8").replace(/^\/\/# sourceMappingURL=.*$/m, "");
    const from = name;
    src = src.replace(/^import \{([^}]*)\} from "(\.[^"]+)";?$/gm, (_, names, spec) => {
      const pairs = names.split(",").map((s) => s.trim()).filter(Boolean).map((s) => s.replace(/\s+as\s+/, ": "));
      return `const { ${pairs.join(", ")} } = __m(${JSON.stringify(resolveName(from, spec))});`;
    });
    src = src.replace(/^export \{([^}]*)\} from "(\.[^"]+)";?$/gm, (_, names, spec) => {
      const list = names.split(",").map((s) => s.trim()).filter(Boolean);
      return `{ const __x = __m(${JSON.stringify(resolveName(from, spec))}); ${list.map((n) => `__e.${n} = __x.${n};`).join(" ")} }`;
    });
    src = src.replace(/^export \* from "(\.[^"]+)";?$/gm, (_, spec) => `Object.assign(__e, __m(${JSON.stringify(resolveName(from, spec))}));`);
    src = src.replace(/^export default (\w+);?$/gm, "__e.default = $1;");
    src = src.replace(/^export \{\};?$/gm, "");
    const names = [];
    src = src.replace(/^export (?:async )?(?:const|let|function\*?|class) ([A-Za-z0-9_$]+)/gm, (m, n) => { names.push(n); return m.replace(/^export /, ""); });
    if (/^(import|export) /m.test(src)) throw new Error(`${name}: an import or export the bundle does not read`);
    out += `__defs[${JSON.stringify(name)}] = (__e) => {\n${src}\n${names.map((n) => `__e.${n} = ${n};`).join("\n")}\n};\n`;
  }
  const bound = Object.fromEntries(spec.namespaces.map((n) => [n.path, n.keep ?? null]));
  out += readFileSync(join(here, "runner.mjs"), "utf8").replace("__BOUND__", JSON.stringify(bound));
  return out;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const target = resolve(process.argv[2] ?? ".");
  execFileSync("npx", ["tsc"], { cwd: root, stdio: "inherit" });
  writeFileSync(join(target, "codemode_index.json"), JSON.stringify(makeIndex(), null, 1) + "\n");
  writeFileSync(join(target, "codemode_runtime.mjs"), bundle());
  console.log("made codemode_index.json and codemode_runtime.mjs in", target);
}
