import { createServer } from "node:http";
import { readFileSync } from "node:fs";
import { createApp } from "./src/app.mjs";
import { totalAfterDiscount } from "./src/pricing.mjs";
import { page, loginPage } from "./src/pages.mjs";

const app = createApp();
const sessions = new Map();
const users = {
  tester: { password: "demo-pass", role: "customer" },
  boss: { password: "demo-boss", role: "admin" },
};
const orders = [
  { id: 1, code: "DS-1001", customer: "Lan", total: 250000, status: "new" },
  { id: 2, code: "DS-1002", customer: "Minh", total: 1200000, status: "paid" },
  { id: 3, code: "DS-1003", customer: "Hoa", total: 90000, status: "shipped" },
];
const wait = (ms) => new Promise((done) => setTimeout(done, ms));
const signedIn = (req) => sessions.get(/sid=(\w+)/.exec(req.headers.cookie ?? "")?.[1]);

function requireLogin(req, res) {
  const user = signedIn(req);
  if (!user) res.status(401).json({ error: "login required" });
  return user;
}
function requirePage(req, res) {
  const user = signedIn(req);
  if (!user) res.redirect("/");
  return user;
}

app.post("/login", (req, res) => {
  const user = users[req.body.username];
  if (!user || user.password !== req.body.password) return res.status(401).json({ error: "wrong user or password" });
  const sid = Math.random().toString(36).slice(2);
  sessions.set(sid, { name: req.body.username, role: user.role });
  res.cookie("sid", sid).json({ ok: true });
});

app.get("/orders", async (req, res) => {
  if (!requireLogin(req, res)) return;
  await wait(800);
  res.json(orders);
});

app.get("/orders/:id", (req, res) => {
  if (!requireLogin(req, res)) return;
  const order = orders.find((o) => o.id === Number(req.params.id));
  if (!order) return res.status(404).json({ error: "order not found" });
  res.json(order);
});

app.post("/orders", (req, res) => {
  if (!requireLogin(req, res)) return;
  const { code, customer, total } = req.body;
  if (!code || !customer || !(total > 0)) return res.status(400).json({ error: "code, customer and total are required" });
  if (orders.some((o) => o.code === code)) return res.status(409).json({ error: "order code already exists" });
  const order = { id: orders.length + 1, code, customer, total: totalAfterDiscount(total), status: "new" };
  orders.push(order);
  res.status(201).json(order);
});

app.put("/orders/:id", (req, res) => {
  if (!requireLogin(req, res)) return;
  const order = orders.find((o) => o.id === Number(req.params.id));
  if (!order) return res.status(404).json({ error: "order not found" });
  if (req.body.customer) order.customer = req.body.customer;
  res.json(order);
});

app.post("/orders/:id/cancel", (req, res) => {
  if (!requireLogin(req, res)) return;
  const order = orders.find((o) => o.id === Number(req.params.id));
  if (!order) return res.status(404).json({ error: "order not found" });
  res.json({ ok: true, message: "Đã hủy đơn" });
});

app.get("/search", (req, res) => {
  if (!requireLogin(req, res)) return;
  const index = orders.findIndex((o) => o.code === req.query.code);
  res.json(index < 0 ? [] : [orders[(index + 1) % orders.length]]);
});

app.get("/", (req, res) => res.html(loginPage()));
app.get("/ui/orders", (req, res) => requirePage(req, res) && res.html(page("Danh sách đơn", "orders")));
app.get("/ui/orders/:id", (req, res) => requirePage(req, res) && res.html(page("Chi tiết đơn", "order")));
app.get("/ui/search", (req, res) => requirePage(req, res) && res.html(page("Tìm kiếm", "search")));
app.get("/ui/reports", (req, res) => requirePage(req, res) && res.html(page("Báo cáo", "reports")));
app.get("/admin", (req, res) => requirePage(req, res) && res.html(page("Quản trị", "admin")));

app.asset("/assets/app.js", (res) => res.script(readFileSync(new URL("./public/app.js", import.meta.url))));
app.asset("/assets/chart.js", async (res) => {
  await wait(4000);
  res.script("window.chartReady = true;");
});

const port = Number(process.env.PORT ?? 8080);
createServer(app.handle).listen(port, "127.0.0.1", () => console.log(`Demo Shop on http://127.0.0.1:${port}`));
