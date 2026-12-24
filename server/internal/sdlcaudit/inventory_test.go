package sdlcaudit

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func inventory(t *testing.T, files map[string]string) Inventory {
	t.Helper()
	inv, err := BuildInventory(packDir(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

func keys(inv Inventory, kind string) []string {
	out := []string{}
	for _, i := range inv.Items {
		if i.Kind == kind {
			out = append(out, i.Key)
		}
	}
	return out
}

func wantKeys(t *testing.T, inv Inventory, kind string, want ...string) {
	t.Helper()
	if got := keys(inv, kind); !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", kind, got, want)
	}
}

func TestInventoryNodeExpressAndNest(t *testing.T) {
	inv := inventory(t, map[string]string{
		"a.js":                 "const router = express.Router();\napp.use('/v1', router);\nrouter.post('/items', save);\napp.get(\"/orders/:id\", handler);\naxios.get('/not/ours', x);\n",
		"orders.controller.ts": "@Controller('orders')\nexport class C {\n  @Get(':id')\n  one() {}\n  @Post()\n  add() {}\n}\n",
		"a.test.js":            "app.get('/in-a-test', x)",
	})
	wantKeys(t, inv, "api", "GET /orders/{}", "POST /orders", "POST /v1/items")
	if i := inv.Items[slices.IndexFunc(inv.Items, func(i Item) bool { return i.Key == "POST /v1/items" })]; i.File != "a.js" || i.Line != 3 {
		t.Errorf("%+v", i)
	}
}

func TestInventorySpringClassPrefix(t *testing.T) {
	inv := inventory(t, map[string]string{"src/main/java/A.java": `@RestController
@RequestMapping("/api")
public class A {
  @PostMapping("/x")
  void x() {}
  @GetMapping(value = {"/y", "/z/{id}"}, produces = "application/json")
  void y() {}
  @RequestMapping(path = "/w", method = {RequestMethod.PUT, RequestMethod.DELETE})
  void w() {}
  @GetMapping
  void root() {}
}`})
	wantKeys(t, inv, "api", "DELETE /api/w", "GET /api", "GET /api/y", "GET /api/z/{}", "POST /api/x", "PUT /api/w")
}

func TestInventoryDotnetRouteTokens(t *testing.T) {
	inv := inventory(t, map[string]string{"OrdersController.cs": `[ApiController]
[Route("api/[controller]")]
public class OrdersController : ControllerBase {
  [HttpGet]
  public IActionResult List() { return Ok(); }
  [HttpPost("{id:int}/pay")]
  public async Task<IActionResult> Pay(int id) { return Ok(); }
}`, "Program.cs": `app.MapGet("/health", () => "ok");`})
	wantKeys(t, inv, "api", "GET /api/orders", "GET /health", "POST /api/orders/{}/pay")
}

func TestInventorySQLAlterAfterCreate(t *testing.T) {
	inv := inventory(t, map[string]string{
		"db/001.sql": "CREATE TABLE IF NOT EXISTS shop.orders (\n  id bigint PRIMARY KEY,\n  -- old, comment\n  total decimal(15, 2) NOT NULL DEFAULT 0,\n  note text,\n  CONSTRAINT c UNIQUE (id, note)\n);\nCREATE TABLE tmp (id int);",
		"db/002.sql": "ALTER TABLE orders ADD COLUMN code varchar(20) NOT NULL, DROP COLUMN note;\nALTER TABLE orders ALTER COLUMN total TYPE varchar(30);\nDROP TABLE tmp;",
	})
	wantKeys(t, inv, "table", "orders")
	wantKeys(t, inv, "column", "orders.code", "orders.id", "orders.total")
	for _, i := range inv.Items {
		if i.Key == "orders.total" && (i.Detail["type"] != "varchar(30)" || i.File != "db/002.sql" || i.Line != 2) {
			t.Errorf("%+v", i)
		}
		if i.Key == "orders.code" && (i.Detail["type"] != "varchar(20)" || i.Detail["required"] != "yes") {
			t.Errorf("%+v", i)
		}
	}
}

func TestInventoryConfigMasksSecrets(t *testing.T) {
	inv := inventory(t, map[string]string{
		"config.yaml":  "payment:\n  api_key: live-7f3a9c21\n  retries: 3\ndb:\n  password: ${DB_PASSWORD}\n",
		".env.example": "# comment\nPORT=8080\nDATABASE_URL=postgres://demo:s3cretpw@db/x\n",
		"src/a.js":     "const password = form.password;\nconst token = 'abc123def456';\n",
	})
	wantKeys(t, inv, "config", "DATABASE_URL", "PORT", "db.password", "payment.api_key", "payment.retries")
	all := ""
	for _, i := range inv.Items {
		all += i.Detail["value"] + " "
	}
	if strings.Contains(all, "7f3a9c21") || strings.Contains(all, "s3cretpw") || !strings.Contains(all, "${DB_PASSWORD}") {
		t.Errorf("values: %s", all)
	}
	var where []string
	for _, h := range inv.Secrets {
		where = append(where, h.File+":"+h.Name)
	}
	if !slices.Equal(where, []string{".env.example:password in a URL", "config.yaml:api_key", "src/a.js:token"}) {
		t.Errorf("secrets %v", where)
	}
}

func TestInventoryScreens(t *testing.T) {
	inv := inventory(t, map[string]string{
		"web/app/(shop)/orders/[id]/page.tsx": "export default function P() {}",
		"src/routes.tsx":                      "import { createBrowserRouter } from 'react-router-dom';\nconst r = [{ path: \"/users\" }, { path: '*' }];",
		"server.js":                           "app.get('/home', (req, res) => res.html(page()));\napp.get('/data', (req, res) => res.json([]));",
	})
	wantKeys(t, inv, "screen", "/home", "/orders/{}", "/users")
	wantKeys(t, inv, "api", "GET /data")
}

func TestInventoryPipelineSteps(t *testing.T) {
	inv := inventory(t, map[string]string{
		".gitlab-ci.yml":           "stages: [test]\n.base: { image: x }\nunit: { stage: test, script: [go test] }\nscan: { stage: test, script: [sonar-scanner] }\n",
		"Jenkinsfile":              "pipeline { stages { stage('Build') { } stage(\"Quét mã\") { } } }",
		".github/workflows/ci.yml": "jobs:\n  a:\n    steps:\n      - uses: actions/checkout@v4\n      - name: Lint\n        run: x\n",
	})
	wantKeys(t, inv, "pipeline", "actions/checkout@v4", "Lint", "unit", "scan", "Build", "Quét mã")
}

func TestCoverageCountsUnknownLanguages(t *testing.T) {
	inv := inventory(t, map[string]string{"a.cbl": "x", "b.js": "x", "readme.md": "x", "node_modules/c.js": "x"})
	if inv.Coverage.Files != 2 || inv.Coverage.Understood != 1 || inv.Coverage.ByLanguage["cobol"] != [2]int{1, 0} {
		t.Errorf("%+v", inv.Coverage)
	}
}

func TestDiffFindsTypeChange(t *testing.T) {
	a := inventory(t, map[string]string{"s.sql": "CREATE TABLE o (total decimal(15,2), gone int);"})
	b := inventory(t, map[string]string{"s.sql": "\n\nCREATE TABLE o (total varchar(30), new int);"})
	d := DiffInventories(a, b)
	if len(d.Added) != 1 || d.Added[0].Key != "o.new" || len(d.Removed) != 1 || d.Removed[0].Key != "o.gone" || len(d.Changed) != 1 || d.Changed[0].After.Detail["type"] != "varchar(30)" {
		t.Errorf("%+v", d)
	}
}

func TestInventoryOfTheDemoProject(t *testing.T) {
	inv, err := BuildInventory(filepath.Join("..", "..", "..", "e2e", "sdlc-audit", "fixture", "v2"))
	if err != nil {
		t.Fatal(err)
	}
	wantKeys(t, inv, "api", "GET /orders", "GET /orders/{}", "GET /search", "POST /login", "POST /orders", "POST /orders/{}/cancel", "PUT /orders/{}")
	wantKeys(t, inv, "screen", "/", "/admin", "/ui/orders", "/ui/orders/{}", "/ui/reports", "/ui/search")
	wantKeys(t, inv, "table", "customers", "orders", "users")
	wantKeys(t, inv, "column", "customers.email", "customers.id", "customers.name", "customers.phone", "orders.code", "orders.created_at", "orders.customer_id", "orders.id", "orders.status", "orders.total", "users.id", "users.role", "users.username")
	wantKeys(t, inv, "config", "DATABASE_URL", "PAYMENT_TIMEOUT", "PORT", "SESSION_TTL_MINUTES", "payment.api_key", "payment.endpoint", "session.ttl_minutes")
	wantKeys(t, inv, "pipeline", "build", "unit-test", "code-quality", "deploy-test")
	if !slices.ContainsFunc(inv.Secrets, func(h SecretHit) bool { return h.File == "config.yaml" && h.Name == "api_key" }) {
		t.Errorf("secrets %+v", inv.Secrets)
	}
	for _, i := range inv.Items {
		if i.Kind == "api" && !strings.HasSuffix(i.File, "server.mjs") {
			t.Errorf("%s points at %s, not at the code", i.Key, i.File)
		}
	}
}
