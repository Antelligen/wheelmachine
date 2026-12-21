
// ---- Code Mode's harness: runs main.ts of the folder it starts in, given `wm`, and writes result.json beside it.
// It is told its run by the environment (WM_BASE_URL, WM_TOKEN, WM_RUN_ID, WM_TIMEOUT_S) and keeps the limits a run has:
// the calls it makes, how many at once, the sandboxes it makes, and the size of its answer. The server keeps the same
// limits where a program goes round this file.
{
  const { Wheelmachine } = __m("index");
  const fsp = await import("node:fs/promises");
  const path = await import("node:path");
  const url = await import("node:url");
  // (the server says them in WM_LIMITS, the same it holds a program to; these are what it says today)
  const LIMITS = { calls: 2000, concurrent: 32, sandboxes: 100, answer: 1_000_000, ...JSON.parse(process.env.WM_LIMITS || "{}") };
  const BOUND = __BOUND__;
  const base = process.env.WM_BASE_URL ?? "";
  const token = process.env.WM_TOKEN ?? "";
  delete process.env.WM_TOKEN;
  const here = process.cwd();

  const stats = { total: 0, by_route: {}, failed: [], timed: [] };
  let inflight = 0;
  let sandboxesMade = 0;
  let limitHit = null;

  const mask = (v) => (typeof v === "string" && token !== "" ? v.split(token).join("[run token]") : v);
  for (const k of ["log", "info", "warn", "error", "debug"]) {
    const was = console[k].bind(console);
    console[k] = (...args) => was(...args.map((a) => (typeof a === "string" ? mask(a) : a)));
  }

  const routeOf = (method, p) => `${method} ${p.replace(/\/(?:m|job|sv|ci|cir|cde|cdr|cdp|run|db|dbk|dbq|dbl)_[0-9a-z]+/g, "/{id}")}`;
  const refused = (limit, message) => {
    limitHit ??= { limit, message };
    return new Response(JSON.stringify({ type: "about:blank", title: "A limit of this program is reached", status: 400, code: "code_limit", detail: message }),
      { status: 400, headers: { "content-type": "application/problem+json" } });
  };
  const realFetch = globalThis.fetch;
  async function fetchOf(input, init) {
    const req = typeof input === "string" || input instanceof URL ? null : input;
    const target = new URL(req ? req.url : String(input));
    const method = String(init?.method ?? req?.method ?? "GET").toUpperCase();
    const route = routeOf(method, target.pathname);
    if (stats.total >= LIMITS.calls) {
      return refused("calls", `this program made ${LIMITS.calls} API calls, the most one run makes: do more in each call (list instead of get, a command that does many things) or split the work across runs`);
    }
    if (inflight >= LIMITS.concurrent) {
      return refused("concurrent_calls", `${LIMITS.concurrent} API calls were already under way, the most at once: work through a list in batches of ${LIMITS.concurrent} or fewer`);
    }
    if (route === "POST /v1/machines/{id}/sandboxes") {
      if (sandboxesMade >= LIMITS.sandboxes) {
        return refused("sandboxes", `this program made ${LIMITS.sandboxes} sandboxes, the most one run makes: delete the ones you are done with and make the rest in another run`);
      }
      sandboxesMade++;
    }
    stats.total++;
    inflight++;
    stats.by_route[route] = (stats.by_route[route] ?? 0) + 1;
    const began = performance.now();
    try {
      const res = await realFetch(input, init);
      if (!res.ok) {
        let body = "";
        try { body = (await res.clone().text()).slice(0, 4000); } catch { /* the body could not be read */ }
        stats.failed.push({ route, status: res.status, body });
      }
      return res;
    } catch (e) {
      stats.failed.push({ route, status: 0, body: String(e?.message ?? e) });
      throw e;
    } finally {
      inflight--;
      stats.timed.push({ route, ms: Math.round(performance.now() - began) });
      if (stats.timed.length > 400) { stats.timed.sort((a, b) => b.ms - a.ms); stats.timed.length = 50; }
    }
  }
  const calls = () => {
    const slowest = [...stats.timed].sort((a, b) => b.ms - a.ms).slice(0, 5);
    return { total: stats.total, by_route: stats.by_route, failed: stats.failed, slowest };
  };

  const client = new Wheelmachine({ apiKey: token, baseURL: base, fetch: fetchOf, maxRetries: 3 });
  const pick = (object, keep) => (keep ? Object.fromEntries(keep.map((k) => [k, object[k].bind(object)])) : object);
  const at = (root, p) => p.split(".").reduce((o, k) => o[k], root);
  const wm = {};
  for (const [p, keep] of Object.entries(BOUND)) {
    const parts = p.split(".");
    const last = parts.pop();
    const holder = parts.reduce((o, k) => (o[k] ??= {}), wm);
    holder[last] = pick(at(client, p), keep);
  }

  let written = false;
  async function finish(doc) {
    if (written) return;
    written = true;
    doc.calls = calls();
    let text;
    try {
      text = JSON.stringify(doc, (_, v) => (typeof v === "bigint" ? String(v) : v));
    } catch {
      doc.result = null;
      doc.state = "failed";
      doc.error = { message: "the program returned a value that cannot be turned into JSON (a loop of objects?): return plain data", line: null };
      text = JSON.stringify(doc);
    }
    await fsp.writeFile(path.join(here, "result.part"), text);
    await fsp.rename(path.join(here, "result.part"), path.join(here, "result.json"));
  }
  const line = (e) => {
    const m = String(e?.stack ?? "").match(/main\.ts:(\d+)/);
    return m ? Number(m[1]) : null;
  };
  const failure = (e) => {
    let message = mask(String(e?.message ?? e));
    if (limitHit && /code_limit|limit of this program/.test(String(e?.message ?? "") + String(e?.code ?? ""))) message = limitHit.message;
    return { message, line: line(e), ...(limitHit ? { limit: limitHit.limit } : {}) };
  };
  process.on("SIGTERM", async () => { await finish({ state: "stopped", result: null, error: null }); process.exit(143); });
  process.on("unhandledRejection", async (e) => { await finish({ state: "failed", result: null, error: failure(e) }); process.exit(1); });

  try {
    const mod = await import(url.pathToFileURL(path.join(here, "main.ts")).href);
    let result = await mod.default(wm);
    if (result === undefined) result = null;
    let text = JSON.stringify(result, (_, v) => (typeof v === "bigint" ? String(v) : v)) ?? "null";
    if (text.length > LIMITS.answer) {
      result = { cut: true, note: `the answer was ${text.length} characters and is cut at ${LIMITS.answer - 400}: return less (a summary, counts, the lines you need)`, text: text.slice(0, LIMITS.answer - 400) };
    }
    await finish({ state: "done", result, error: null });
  } catch (e) {
    await finish({ state: "failed", result: null, error: failure(e) });
  }
  process.exit(0);
}
