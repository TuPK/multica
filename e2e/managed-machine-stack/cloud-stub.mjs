// Local stand-in for Delegora Cloud, used only by the managed-machine e2e run.
//
// - GET /api/v1/internal/entitlement-policies/{workspace}: every workspace is
//   entitled to a managed machine (the managed_machine gate is off, not enforced).
// - /api/v1/nodes*: a node create answers a node that is not running yet, so the
//   app shows "preparing" until the test registers the runtime.
//
// Usage: node cloud-stub.mjs   (listens on CLOUD_STUB_PORT, default 18943)

import http from "node:http";

const port = Number(process.env.CLOUD_STUB_PORT ?? 18943);

function send(res, status, body) {
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(body));
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url ?? "/", "http://stub");

  // Drain the request body so keep-alive connections stay healthy.
  req.resume();
  req.on("end", () => {
    if (req.method === "GET" && url.pathname.startsWith("/api/v1/internal/entitlement-policies/")) {
      return send(res, 200, {
        schema_version: 1,
        policy_revision: 1,
        subscription_version: 1,
        valid_until: new Date(Date.now() + 3600_000).toISOString(),
        valid_for_seconds: 300,
        gates: { autopilot_runs: { action: "off" }, managed_machine: { action: "off" } },
        features: {},
      });
    }
    if (url.pathname.startsWith("/api/v1/nodes")) {
      return send(res, 200, { id: "stub-node", status: "pending" });
    }
    if (url.pathname === "/healthz") return send(res, 200, { ok: true });
    send(res, 404, { code: "not_found" });
  });
});

server.listen(port, "127.0.0.1", () => {
  console.log(`cloud-stub listening on 127.0.0.1:${port}`);
});
