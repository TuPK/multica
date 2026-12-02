// Renders the v5 Fanpage slides (1080x1350, 4:5) from SVG with sharp.
// Run from the repo root: node marketing/assets/render-v5.mjs
// Font: Noto Sans (system font with full Vietnamese coverage).
import sharp from "sharp";
const dir = new URL(".", import.meta.url).pathname;

const W = 1080;
const H = 1350;
const M = 80; // minimum margin on every edge
const BG = "#0b0b0c";
const INK = "#F4F1EA";
const MUTED = "#9A9A96";
const AMBER = "#FFB347";
const PANEL = "#17171a";
const FONT = "'Noto Sans', 'DejaVu Sans', sans-serif";

const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const T = (x, y, size, weight, text, fill = INK, anchor = "start") =>
  `<text x="${x}" y="${y}" font-family="${FONT}" font-weight="${weight}" font-size="${size}" fill="${fill}" text-anchor="${anchor}">${esc(text)}</text>`;
// Several lines with a fixed line height. Each line is [text, fill?].
const L = (x, y, size, weight, lines, lh = 1.3, defFill = INK) =>
  lines
    .map((ln, i) => {
      const [text, fill] = Array.isArray(ln) ? ln : [ln, defFill];
      return T(x, Math.round(y + i * size * lh), size, weight, text, fill);
    })
    .join("");

// Logo mark, same paths as render.mjs, scaled to sit inside the margins at top right.
const LOGO = `<g transform="translate(770 24) scale(0.25)"><path d="M326 280H466A232 232 0 0 1 466 744H326" fill="none" stroke="${INK}" stroke-width="96"/><circle cx="698" cy="512" r="46" fill="${AMBER}"/></g>`;

const frame = (body, tag) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}">` +
  `<rect width="${W}" height="${H}" fill="${BG}"/>${LOGO}` +
  T(M, 150, 30, 700, tag, AMBER) +
  body +
  T(M, 1255, 32, 400, "delegora.io.vn", MUTED) +
  `</svg>`;

const card = (x, y, w, h, fill = PANEL, stroke = "none") =>
  `<rect x="${x + 3}" y="${y}" width="${w - 6}" height="${h}" rx="28" fill="${fill}" stroke="${stroke}" stroke-width="3"/>`;

const slides = {};

// ---------- Tuesday: album, 5 slides ----------
slides["v5-tue-tips-1.png"] = frame(
  L(M, 480, 80, 700, ["Giao việc cho", "agent mà kết quả", ["lệch ý?", AMBER]], 1.25) +
    L(M, 800, 44, 400, ["5 dòng thường bị thiếu", "trong một yêu cầu giao việc."], 1.4, INK) +
    T(M, 1040, 36, 600, "Vuốt để xem →", AMBER),
  "MẸO GIAO VIỆC · 1/5"
);

slides["v5-tue-tips-2.png"] = frame(
  T(M, 300, 62, 700, "1  Nói kết quả,") +
    T(M, 380, 62, 700, "không nói hành động", AMBER) +
    card(M, 470, 920, 190) +
    T(120, 535, 30, 700, "TRƯỚC", MUTED) +
    T(120, 605, 42, 400, "“Làm báo cáo doanh thu tuần.”") +
    card(M, 700, 920, 400, "#1f1a12", AMBER) +
    T(120, 765, 30, 700, "SAU", AMBER) +
    L(120, 835, 40, 400, [
      "Báo cáo 1 trang: doanh thu",
      "theo 3 kênh, so với tuần trước,",
      "3 món bán chạy nhất.",
      "Số nào lệch thì đánh dấu.",
    ], 1.4),
  "MẸO GIAO VIỆC · 2/5"
);

slides["v5-tue-tips-3.png"] = frame(
  T(M, 460, 62, 700, "2  Hạn chót có chỗ sửa", INK) +
    L(M, 540, 40, 400, ["Cần xem lúc Thứ Hai 9:00?", "Đặt hạn bản đầu: Thứ Sáu 15:00."], 1.4, MUTED) +
    T(M, 800, 62, 700, "3  Một người nhận việc", AMBER) +
    L(M, 880, 40, 400, ["Không giao cho “cả nhóm”.", "Ghi người làm và người duyệt."], 1.4, MUTED),
  "MẸO GIAO VIỆC · 3/5"
);

slides["v5-tue-tips-4.png"] = frame(
  T(M, 460, 62, 700, "4  Điểm kiểm tra") +
    L(M, 540, 40, 400, ["Giai đoạn 1: số liệu thô.", "Giai đoạn 2: báo cáo, để ở", "Backlog đến khi bạn xem xong."], 1.4, MUTED) +
    T(M, 860, 62, 700, "5  Ranh giới quyết định", AMBER) +
    L(M, 940, 40, 400, ["Ghi rõ việc agent tự quyết", "và việc phải hỏi lại bạn."], 1.4, MUTED),
  "MẸO GIAO VIỆC · 4/5"
);

slides["v5-tue-tips-5.png"] = frame(
  T(M, 300, 62, 700, "Một yêu cầu đủ 5 dòng") +
    card(M, 360, 920, 760) +
    [
      ["Kết quả", "Báo cáo 1 trang, số lệch có đánh dấu"],
      ["Hạn", "Thứ Sáu 15:00, sửa trong hôm đó"],
      ["Người làm", "Một agent. Người duyệt: bạn"],
      ["Kiểm tra", "Bảng số thô trước, báo cáo sau"],
      ["Ranh giới", "Không tự đổi cách tính doanh thu"],
    ]
      .map(([k, v], i) => T(120, 430 + i * 140, 28, 700, k.toUpperCase(), AMBER) + T(120, 480 + i * 140, 38, 400, v))
      .join(""),
  "MẸO GIAO VIỆC · 5/5"
);

// ---------- Thursday: question, 1 slide ----------
slides["v5-thu-question-1.png"] = frame(
  L(M, 290, 58, 700, ["Cuối tháng, bạn giao", ["việc nào cho agent trước?", AMBER]], 1.25) +
    card(M, 450, 920, 340) +
    T(120, 520, 30, 700, "HƯỚNG 1", AMBER) +
    L(120, 585, 44, 700, ["Đối chiếu hóa đơn", "với bảng kê"], 1.25) +
    L(120, 710, 36, 400, ["Lặp lại, có số để kiểm."], 1.3, MUTED) +
    card(M, 830, 920, 340) +
    T(120, 900, 30, 700, "HƯỚNG 2", AMBER) +
    L(120, 965, 44, 700, ["Soạn trả lời khách", "hỏi giá"], 1.25) +
    L(120, 1090, 36, 400, ["Nhanh, nhưng chữ đi ra ngoài."], 1.3, MUTED),
  "CÂU HỎI TUẦN NÀY"
);

// ---------- Saturday: product diagram, 2 slides ----------
const arrow = (x, y1, y2) =>
  `<path d="M${x} ${y1}V${y2 - 14}" stroke="${MUTED}" stroke-width="5" fill="none"/><path d="M${x - 16} ${y2 - 30}L${x} ${y2 - 8}L${x + 16} ${y2 - 30}" stroke="${MUTED}" stroke-width="5" fill="none"/>`;

slides["v5-sat-product-1.png"] = frame(
  T(M, 300, 62, 700, "Agent đề xuất.") +
    T(M, 380, 62, 700, "Bạn quyết định.", AMBER) +
    card(M, 450, 920, 160) +
    T(120, 515, 30, 700, "BƯỚC 1", AMBER) +
    T(120, 575, 42, 400, "Đội agent soạn đề xuất") +
    arrow(540, 610, 680) +
    card(M, 680, 920, 160) +
    T(120, 745, 30, 700, "BƯỚC 2", AMBER) +
    T(120, 805, 42, 400, "Đề xuất chờ ở mục Quyết định") +
    arrow(540, 840, 910) +
    card(M, 910, 920, 220, "#1f1a12", AMBER) +
    T(120, 975, 30, 700, "BƯỚC 3 · BẠN", AMBER) +
    L(120, 1035, 40, 400, ["Duyệt, Từ chối,", "Yêu cầu chỉnh sửa, Quyết định sau"], 1.3) +
    T(M, 1195, 28, 400, "Sơ đồ minh họa", MUTED),
  "SẢN PHẨM · 1/2"
);

slides["v5-sat-product-2.png"] = frame(
  T(M, 300, 62, 700, "Ai làm gì") +
    card(M, 360, 920, 330) +
    T(120, 425, 30, 700, "AGENT LÀM", AMBER) +
    L(120, 490, 40, 400, ["Tìm dẫn chứng, so các phương án,", "nêu chi phí và rủi ro, rồi đề nghị."], 1.4) +
    T(120, 640, 32, 400, "Agent không bấm duyệt được.", MUTED) +
    card(M, 730, 920, 360, "#1f1a12", AMBER) +
    T(120, 795, 30, 700, "BẠN QUYẾT ĐỊNH", AMBER) +
    L(120, 860, 40, 400, ["Duyệt, từ chối, xin sửa hoặc để sau.", "Chưa duyệt thì việc chưa bắt đầu."], 1.4) +
    T(M, 1195, 28, 400, "Sơ đồ minh họa", MUTED),
  "SẢN PHẨM · 2/2"
);

// Render, then verify size and that nothing but background lies inside the margin band.
let failed = false;
for (const [name, svg] of Object.entries(slides)) {
  const out = dir + name;
  await sharp(Buffer.from(svg), { density: 72 }).resize(W, H).png().toFile(out);
  const meta = await sharp(out).metadata();
  const { data, info } = await sharp(out).removeAlpha().raw().toBuffer({ resolveWithObject: true });
  let intrusions = 0;
  for (let y = 0; y < info.height; y++) {
    for (let x = 0; x < info.width; x++) {
      const inBand = x < M || x >= W - M || y < M || y >= H - M;
      if (!inBand) continue;
      const i = (y * info.width + x) * 3;
      if (data[i] > 24 || data[i + 1] > 24 || data[i + 2] > 24) intrusions++;
    }
  }
  const ok = meta.width === W && meta.height === H && intrusions === 0;
  if (!ok) failed = true;
  console.log(ok ? "ok  " : "FAIL", name, `${meta.width}x${meta.height}`, `margin pixels: ${intrusions}`);
}
if (failed) process.exitCode = 1;
