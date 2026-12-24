const style = `body{font-family:sans-serif;margin:2rem;max-width:60rem}nav a{margin-right:1rem}
table{border-collapse:collapse}td,th{border:1px solid #888;padding:.4rem .8rem}
button{padding:.5rem 1rem;border:0;border-radius:4px;background:#1a56db;color:#fff}
.main{background:#9ec5fe;color:#e8f1ff}`;

const shell = (title, body) => `<!doctype html><html lang="vi"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>${title} · Demo Shop</title>
<style>${style}</style></head><body>${body}</body></html>`;

export const loginPage = () =>
  shell(
    "Đăng nhập",
    `<main><h1>Đăng nhập</h1><form id="login"><p><label>Tên đăng nhập <input name="username" autocomplete="username"></label></p>
<p><label>Mật khẩu <input name="password" type="password" autocomplete="current-password"></label></p>
<button>Đăng nhập</button><p role="alert" id="message"></p></form></main><script src="/assets/app.js"></script>`,
  );

const views = {
  orders: `<button class="main" id="create">Tạo đơn</button><p id="state">Đang tải…</p><table id="orders"><thead><tr><th>Mã</th><th>Khách</th><th>Tổng tiền</th><th>Trạng thái</th></tr></thead><tbody></tbody></table>`,
  order: `<dl id="order"></dl><button id="cancel">Hủy đơn</button><p role="status" id="message"></p>`,
  search: `<label>Mã đơn <input id="code" tabindex="-1"></label> <button id="find">Tìm</button><ul id="results"></ul>`,
  reports: `<script src="/assets/chart.js"></script><h2>Doanh thu theo tháng</h2><p>Tháng này: 1.540.000 đ</p>`,
  admin: `<h2>Người dùng</h2><ul><li>tester (khách hàng)</li><li>boss (quản trị)</li></ul>`,
};

export const page = (title, view) =>
  shell(
    title,
    `<nav aria-label="Chính"><a href="/ui/orders">Đơn hàng</a><a href="/ui/search">Tìm kiếm</a><a href="/ui/reports">Báo cáo</a><a href="/admin">Quản trị</a></nav>
<main data-view="${view}"><h1>${title}</h1>${views[view]}</main><script src="/assets/app.js"></script>`,
  );
