#!/usr/bin/env bash
# Tests scripts/9router-setup.sh against a fake 9router admin API. Run with:
#   bash scripts/9router-setup.test.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SCRIPT="$ROOT/scripts/9router-setup.sh"
WORK="$(mktemp -d)"
trap 'kill "${SERVER_PID:-0}" 2>/dev/null || true; rm -rf "$WORK"' EXIT

PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
export NINEROUTER_ADMIN_URL="http://127.0.0.1:$PORT"
export NINEROUTER_SKIP_START=1
export FAKE_STATE="$WORK/state.json"
export FAKE_LOG="$WORK/requests.log"
FAKE_LOGIN_PASSWORD_FILE="$WORK/expected-password"

# A stand-in for the 9router admin API: login, provider connections and API keys.
cat > "$WORK/fake9router.py" <<'PY'
import json, os, sys
from http.server import BaseHTTPRequestHandler, HTTPServer

STATE = os.environ["FAKE_STATE"]
LOG = os.environ["FAKE_LOG"]
PASSWORD = open(sys.argv[2]).read().strip()

def load():
    if not os.path.exists(STATE):
        return {"connections": [], "keys": []}
    return json.load(open(STATE))

def save(state):
    json.dump(state, open(STATE, "w"))

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def _send(self, code, body, cookie=None):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        if cookie:
            self.send_header("Set-Cookie", cookie)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _body(self):
        length = int(self.headers.get("Content-Length", 0))
        return json.loads(self.rfile.read(length) or b"{}")

    def _record(self, method, path):
        with open(LOG, "a") as f:
            f.write(f"{method} {path}\n")

    def do_GET(self):
        self._record("GET", self.path)
        if self.path == "/api/settings":
            return self._send(401, {"error": "Unauthorized"})
        if not self.headers.get("Cookie"):
            return self._send(401, {"error": "Unauthorized"})
        if self.path == "/api/providers":
            return self._send(200, {"connections": load()["connections"]})
        self._send(404, {"error": "not found"})

    def do_POST(self):
        self._record("POST", self.path)
        body = self._body()
        if self.path == "/api/auth/login":
            if body.get("password") != PASSWORD:
                return self._send(401, {"success": False})
            return self._send(200, {"success": True}, cookie="auth=ok; Path=/")
        if not self.headers.get("Cookie"):
            return self._send(401, {"error": "Unauthorized"})
        state = load()
        if self.path == "/api/providers":
            conn = {"id": f"c{len(state['connections']) + 1}", "provider": body["provider"], "name": body.get("name", "")}
            state["connections"].append(conn)
            save(state)
            return self._send(200, {"connection": conn})
        if self.path == "/api/keys":
            key = f"sk-fake-{len(state['keys']) + 1}"
            state["keys"].append({"name": body["name"], "key": key})
            save(state)
            return self._send(200, {"key": key, "name": body["name"]})
        self._send(404, {"error": "not found"})

HTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
PY

printf 'test-login-password' > "$FAKE_LOGIN_PASSWORD_FILE"
python3 "$WORK/fake9router.py" "$PORT" "$FAKE_LOGIN_PASSWORD_FILE" &
SERVER_PID=$!
for _ in $(seq 1 50); do
  if curl -s -o /dev/null "http://127.0.0.1:$PORT/api/settings"; then break; fi
  sleep 0.1
done

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

env_value() {
  python3 - "$1" "$2" <<'PY'
import sys
value = ""
for line in open(sys.argv[1]):
    if line.startswith(sys.argv[2] + "="):
        value = line.rstrip("\n")[len(sys.argv[2]) + 1:]
print(value, end="")
PY
}

count_requests() {
  if [ -f "$FAKE_LOG" ]; then grep -c "^$1 $2\$" "$FAKE_LOG" || true; else echo 0; fi
}

# Case 1: a fresh .env with a Gemini key gets secrets, knowledge settings and a provider.
ENV1="$WORK/env1"
cat > "$ENV1" <<'EOF'
NINEROUTER_INITIAL_PASSWORD=test-login-password
GEMINI_API_KEY=test-gemini-key
KNOWLEDGE_SSRF_WHITELIST_EXTRA=
EOF
rm -f "$FAKE_STATE" "$FAKE_LOG"
bash "$SCRIPT" --env-file "$ENV1" --compose /dev/null >"$WORK/out1" 2>&1 || { cat "$WORK/out1"; fail "case 1 exited non-zero"; }

for key in NINEROUTER_JWT_SECRET NINEROUTER_API_KEY_SECRET NINEROUTER_MACHINE_ID_SALT; do
  [ -n "$(env_value "$ENV1" "$key")" ] || fail "case 1: $key was not generated"
done
[ "$(env_value "$ENV1" KNOWLEDGE_EMBEDDING_URL)" = "http://9router:20128/v1" ] || fail "case 1: embedding URL not set"
[ "$(env_value "$ENV1" KNOWLEDGE_EMBEDDING_MODEL)" = "gemini/gemini-embedding-001" ] || fail "case 1: embedding model not set"
[ "$(env_value "$ENV1" KNOWLEDGE_EMBEDDING_DIMENSION)" = "1536" ] || fail "case 1: dimension not set"
[ "$(env_value "$ENV1" KNOWLEDGE_SSRF_WHITELIST_EXTRA)" = "9router,host.docker.internal" ] || fail "case 1: SSRF whitelist not set"
[ "$(env_value "$ENV1" KNOWLEDGE_LLM_API_KEY)" = "sk-fake-1" ] || fail "case 1: API key not written"
[ "$(env_value "$ENV1" KNOWLEDGE_EMBEDDING_API_KEY)" = "sk-fake-1" ] || fail "case 1: embedding API key not written"
[ "$(count_requests POST /api/providers)" = 1 ] || fail "case 1: expected one provider connection"
[ "$(count_requests POST /api/keys)" = 1 ] || fail "case 1: expected one API key"
if grep -q "sk-fake-1" "$WORK/out1"; then fail "case 1: the API key was printed"; fi
if grep -q "test-gemini-key" "$WORK/out1"; then fail "case 1: the Gemini key was printed"; fi
python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); assert d["connections"][0]["provider"]=="gemini"' "$FAKE_STATE" || fail "case 1: provider is not gemini"

# Case 2: running again changes nothing and creates nothing.
before="$(cat "$ENV1")"
bash "$SCRIPT" --env-file "$ENV1" --compose /dev/null >"$WORK/out2" 2>&1 || { cat "$WORK/out2"; fail "case 2 exited non-zero"; }
[ "$before" = "$(cat "$ENV1")" ] || fail "case 2: .env changed on the second run"
[ "$(count_requests POST /api/providers)" = 1 ] || fail "case 2: provider was added again"
[ "$(count_requests POST /api/keys)" = 1 ] || fail "case 2: key was created again"

# Case 3: without a Gemini key the script stops before creating anything, with a clear message.
ENV3="$WORK/env3"
cat > "$ENV3" <<'EOF'
NINEROUTER_INITIAL_PASSWORD=test-login-password
GEMINI_API_KEY=
EOF
rm -f "$FAKE_STATE" "$FAKE_LOG"
if bash "$SCRIPT" --env-file "$ENV3" --compose /dev/null >"$WORK/out3" 2>&1; then
  fail "case 3: expected failure without GEMINI_API_KEY"
fi
grep -q "GEMINI_API_KEY is empty" "$WORK/out3" || fail "case 3: message does not name GEMINI_API_KEY"
[ "$(count_requests POST /api/providers)" = 0 ] || fail "case 3: a provider was added without a key"

# Case 4: a wrong password fails at login and names the cause.
ENV4="$WORK/env4"
cat > "$ENV4" <<'EOF'
NINEROUTER_INITIAL_PASSWORD=wrong-password
GEMINI_API_KEY=test-gemini-key
EOF
if bash "$SCRIPT" --env-file "$ENV4" --compose /dev/null >"$WORK/out4" 2>&1; then
  fail "case 4: expected login failure"
fi
grep -q "login to 9router failed" "$WORK/out4" || fail "case 4: login failure not reported"

echo "9router-setup tests passed"
