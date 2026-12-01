import sharp from "sharp";
import { writeFileSync } from "node:fs";
const dir = new URL(".", import.meta.url).pathname;
const D = `<g transform="translate(790 90) scale(0.3)"><path d="M326 280H466A232 232 0 0 1 466 744H326" fill="none" stroke="#F4F1EA" stroke-width="96"/><circle cx="698" cy="512" r="46" fill="#FFB347"/></g>`;
const base = (body, foot) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1080 1080" width="1080" height="1080"><rect width="1080" height="1080" fill="#0b0b0c"/>${D}${body}<text x="80" y="1000" font-family="Inter, Helvetica, Arial, sans-serif" font-size="34" fill="#9A9A96">${foot}</text></svg>`;
const T = (x, y, s, w, t, c = "#F4F1EA") => `<text x="${x}" y="${y}" font-family="Inter, Helvetica, Arial, sans-serif" font-weight="${w}" font-size="${s}" fill="${c}">${t}</text>`;
const slides = {
  "post1-intro.png": base(
    T(80, 420, 96, 700, "Đội nhân viên AI,") + T(80, 530, 96, 700, "làm việc như một") + T(80, 640, 96, 700, "công ty thật.", "#FFB347") +
    T(80, 740, 40, 400, "Agent nhận việc đúng chuyên môn,") + T(80, 790, 40, 400, "chuyển cho đồng đội, và chỉ dừng lại") + T(80, 840, 40, 400, "ở bước cần bạn duyệt."), "delegora.io.vn"),
  "post2-tips.png": base(
    T(80, 420, 84, 700, "Giao việc rõ ràng") + T(80, 510, 84, 700, "làm đúng ngay lần đầu") +
    T(80, 600, 46, 600, "1  Kết quả mong muốn", "#F4F1EA") + T(80, 670, 46, 600, "2  Hạn chót", "#F4F1EA") + T(80, 740, 46, 600, "3  Người duyệt", "#FFB347"), "delegora.io.vn"),
  "post3-question.png": base(
    T(80, 420, 84, 700, "Việc nào nên giao") + T(80, 510, 84, 700, "đi trước trong tuần?") +
    T(80, 620, 44, 500, "A  Báo cáo tuần") + T(80, 685, 44, 500, "B  Trả lời khách hàng") + T(80, 750, 44, 500, "C  Tổng hợp dữ liệu") + T(80, 815, 44, 500, "D  Lên lịch họp", "#FFB347"), "Bình luận chữ cái bạn chọn · delegora.io.vn"),
};
for (const [name, svg] of Object.entries(slides)) {
  await sharp(Buffer.from(svg), { density: 200 }).resize(1080, 1080).png().toFile(dir + name);
  console.log("wrote", name);
}
