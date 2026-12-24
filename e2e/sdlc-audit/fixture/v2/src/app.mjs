// A few lines of routing in the style of Express, so the demo needs no package.
export function createApp() {
  const routes = [];
  const add = (method) => (path, handler) => {
    const names = [];
    const pattern = path.replace(/:(\w+)/g, (_, name) => (names.push(name), "([^/]+)"));
    routes.push({ method, pattern: new RegExp(`^${pattern}$`), names, handler });
  };
  const assets = new Map();

  async function handle(req, raw) {
    const url = new URL(req.url, "http://localhost");
    const res = reply(raw);
    const asset = req.method === "GET" && assets.get(url.pathname);
    if (asset) return asset(res);
    for (const r of routes) {
      const m = r.method === req.method && r.pattern.exec(url.pathname);
      if (!m) continue;
      req.params = Object.fromEntries(r.names.map((n, i) => [n, decodeURIComponent(m[i + 1])]));
      req.query = Object.fromEntries(url.searchParams);
      try {
        req.body = await readBody(req);
      } catch {
        return res.status(400).json({ error: "body is not valid JSON" });
      }
      return r.handler(req, res);
    }
    res.status(404).json({ error: "not found" });
  }
  return { get: add("GET"), post: add("POST"), put: add("PUT"), delete: add("DELETE"), asset: (p, h) => assets.set(p, h), handle };
}

function reply(raw) {
  const send = (type, body) => {
    raw.setHeader("content-type", `${type}; charset=utf-8`);
    raw.end(body);
    return true;
  };
  const res = {
    status: (code) => ((raw.statusCode = code), res),
    cookie: (name, value) => (raw.setHeader("set-cookie", `${name}=${value}; HttpOnly; Path=/; SameSite=Lax`), res),
    json: (value) => send("application/json", JSON.stringify(value)),
    html: (value) => send("text/html", value),
    script: (value) => send("text/javascript", value),
    redirect: (to) => (raw.writeHead(302, { location: to }), raw.end()),
  };
  return res;
}

async function readBody(req) {
  let text = "";
  for await (const chunk of req) text += chunk;
  return text ? JSON.parse(text) : {};
}
