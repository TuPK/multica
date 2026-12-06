# Chặn DB và .env ở tầng runtime

Trạng thái: triển khai một phần. Claude có lớp chặn; kiro (runtime của SDLC Code Reviewer) chưa có lớp chặn quyền và đây là khoảng trống đã ghi rõ bên dưới.

## Vì sao

Trong lượt đo S7 của lớp Verify pass, 11/36 run của agent đọc `.env`, chạy `psql` tới DB dùng chung và chạy `go test` trái prompt. Prompt là ràng buộc mềm, nên cần chặn ở tầng runtime.

## Hiện trạng (đọc mã)

- **Env của tiến trình agent.** `server/pkg/agent/claude.go` `mergeEnv` nối `os.Environ()` của daemon với env của task, chỉ bỏ `DELEGORA_*` và biến nội bộ của Claude Code. `buildEnv` được nhiều backend dùng, trong đó có kiro. Biến DB có trong môi trường daemon sẽ đi tới agent qua đường này. Codex dùng `b.cfg.Env` (`server/pkg/agent/codex_process.go`), không đi qua `buildEnv`; đường env của codex chưa được kiểm chi tiết.
- **Env do daemon đặt cho task.** `server/internal/daemon/daemon.go` `taskDelegoraEnvironment` chỉ đặt `DELEGORA_*`, `TMPDIR`, `TMP`, `TEMP`. `custom_env` của agent đi qua `isBlockedEnvKey` (chặn `DELEGORA_*` và biến hệ thống).
- **Thư mục làm việc.** Chế độ `in_place` (`server/internal/daemon/local_directory.go`) chạy ngay trong thư mục repo của người dùng, nên file `.env` đang có trong repo sẽ nằm trong cwd. Chế độ `worktree` (`server/internal/daemon/execenv/local_worktree.go`) tạo git worktree với `--exclude-standard`, nên file bị gitignore như `.env` không được sao chép vào worktree.
- **Quyền.**
  - Claude: `buildClaudeArgs` (`server/pkg/agent/claude.go`) truyền `--permission-mode bypassPermissions` và `--disallowedTools`. Đã có tiền lệ deny qua `--disallowedTools` cho `Skill(...)`.
  - Kiro: `server/pkg/agent/kiro.go` luôn truyền `acp --trust-all-tools`. Daemon cũng tự duyệt `session/request_permission` (ghi chú trong cùng file). Vì vậy không có cơ chế deny nào của kiro có hiệu lực ở đây.
- **Runtime của SDLC Code Reviewer.** Agent này chạy trên runtime có provider `kiro`, chế độ `local`. Đã xác nhận bằng `delegora agent get <id> --output json` (chỉ đọc).

## Thiết kế đã triển khai

1. **Lọc env cho mọi backend đi qua `mergeEnv`.** `isForkBlockedChildEnvKey` (`server/pkg/agent/runtime_block_fork.go`) loại các biến có tiền tố `DATABASE_` hoặc `PG`, và hai tên `DB_URL`, `DB_PASSWORD`. Việc loại áp dụng cho cả env kế thừa và `custom_env`.
   - GIẢ ĐỊNH: `custom_env` có `DATABASE_URL` cũng bị loại. Nếu người dùng cần biến này cho việc khác, quyết định này phải được xem lại.
2. **Deny cho Claude.** `claudeForkDenyRules()` được nối vào `--disallowedTools`: `Bash(psql:*)`, `Bash(dropdb:*)`, `Bash(createdb:*)`, `Bash(pg_dump:*)`, `Bash(pg_restore:*)`, `Read(**/.env*)`, `Read(//**/.env*)`.

Phần fork nằm trong `runtime_block_fork.go`. Trong upstream `claude.go` chỉ có hai dòng hook.

## Khoảng trống (không hứa là đã chặn)

- **Kiro (Reviewer).** Không có deny hiệu lực, vì `--trust-all-tools` và việc daemon tự duyệt quyền. Lớp env ở trên vẫn áp dụng cho kiro, nhưng không chặn việc đọc file. Các cách giảm thiểu khả thi:
  - (a) Chạy Reviewer ở chế độ `worktree`, để cwd không có `.env`. Agent vẫn có thể đọc đường dẫn tuyệt đối tới repo gốc, nên đây chỉ là giảm thiểu.
  - (b) Muốn chặn thật, daemon phải tự từ chối `session/request_permission` theo nội dung lệnh. Điều này cần đổi kiro sang `--trust-tools` để kiro hỏi, rồi thiết kế quy tắc từ chối riêng. Chưa làm.
- **Claude.** Luật `Read(...)` chỉ áp cho công cụ Read. Lệnh Bash như `cat` hoặc một script Python vẫn đọc được `.env`. Deny theo tiền tố lệnh Bash có thể bị vượt bằng đường dẫn đầy đủ hoặc wrapper. Đây là lớp giảm thiểu, không phải sandbox.
- **Chưa kiểm chứng bằng lượt agent thật.** Theo ràng buộc của phiên, không chạy lượt agent thật. Cú pháp luật của Claude Code 2.1.x chưa được xác minh bằng lượt chạy.

## Kiểm

Chỉ chạy test không cần DB, trong `server/pkg/agent`. Kết quả được ghi trong báo cáo của phiên triển khai.
