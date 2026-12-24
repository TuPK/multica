const $ = (id) => document.getElementById(id);
const call = async (method, url, body) => {
  const res = await fetch(url, { method, headers: { "content-type": "application/json" }, body: body && JSON.stringify(body) });
  return { ok: res.ok, data: await res.json() };
};
const view = document.querySelector("main").dataset.view;

if ($("login"))
  $("login").addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = Object.fromEntries(new FormData(event.target));
    const { ok } = await call("POST", "/login", form);
    if (ok) location.href = "/ui/orders";
    else $("message").textContent = "Sai tên đăng nhập hoặc mật khẩu";
  });

if (view === "orders")
  call("GET", "/orders").then(({ data }) => {
    $("state").textContent = `${data.length} đơn`;
    for (const o of data) {
      const row = $("orders").tBodies[0].insertRow();
      const link = document.createElement("a");
      link.href = `/ui/orders/${o.id}`;
      link.textContent = o.code;
      row.insertCell().append(link);
      for (const v of [o.customer, o.total, o.status]) row.insertCell().textContent = v;
    }
  });

if (view === "order") {
  const id = location.pathname.split("/").pop();
  const show = async () => {
    const { data } = await call("GET", `/orders/${id}`);
    $("order").replaceChildren(
      ...["code", "customer", "total", "status"].flatMap((k) => {
        const dt = document.createElement("dt");
        const dd = document.createElement("dd");
        dt.textContent = k;
        dd.textContent = data[k];
        dd.id = `order-${k}`;
        return [dt, dd];
      }),
    );
  };
  show();
  $("cancel")?.addEventListener("click", async () => {
    const { data } = await call("POST", `/orders/${id}/cancel`);
    $("message").textContent = data.message;
    show();
  });
}

if (view === "search")
  $("find").addEventListener("click", async () => {
    const { data } = await call("GET", `/search?code=${encodeURIComponent($("code").value)}`);
    $("results").replaceChildren(
      ...data.map((o) => Object.assign(document.createElement("li"), { textContent: `${o.code} · ${o.customer}` })),
    );
  });
