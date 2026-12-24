//go:build audittools && !windows

package sdlcaudit

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// demoApp starts a version of the demo project and gives an audit of it that uses the tools
// installed on this machine.
func demoApp(t *testing.T, version string) (*Run, string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cmd := exec.Command("node", filepath.Join(filepath.Dir(file), "../../../e2e/sdlc-audit/fixture", version, "server.mjs"))
	cmd.Env = append(os.Environ(), "PORT="+addr[len("127.0.0.1:"):])
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	base := "http://" + addr
	for i := 0; ; i++ {
		if res, err := http.Get(base); err == nil {
			res.Body.Close()
			break
		} else if i == 100 {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Setenv("SHOP_USER", "tester")
	t.Setenv("SHOP_PASSWORD", "demo-pass")
	profile := fmt.Sprintf("product: { name: Demo Shop, site: test }\nenvironment:\n  base_url: %s\n  disposable: true\n  login: { user_env: SHOP_USER, password_env: SHOP_PASSWORD }\n", base)
	r := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": srs, ProfileFile: profile})})
	if err := writeJSON(r.path("trace.json"), Trace{}); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if rep, err := Doctor(t.Context(), DoctorOptions{Home: home}); err != nil || !rep.Web {
		t.Skipf("run `delegora audit doctor --install` first: %+v %v", rep, err)
	}
	return r, home
}

const demoScripts = `import { test, expect } from "audit-web";
test("TC-01: orders are listed", async ({ page }) => {
  await page.goto("/ui/orders");
  await expect(page.locator("#state")).toHaveText("3 đơn");
});
test("TC-02: search finds the order", async ({ page }) => {
  await page.goto("/ui/search");
  await page.getByLabel("Mã đơn").fill("DS-1001");
  await page.getByRole("button", { name: "Tìm" }).click();
  await expect(page.getByRole("listitem")).toHaveText(/DS-1001/);
});
test("TC-03: a cancelled order is cancelled", async ({ page }) => {
  await page.goto("/ui/orders/2");
  await page.getByRole("button", { name: "Hủy đơn" }).click();
  await expect(page.locator("#order-status")).toHaveText("cancelled");
});
test("TC-04: another host cannot be reached", async ({ page }) => {
  await page.goto("/ui/orders");
  const reached = await page.evaluate(() => fetch(["http:/", "example.org", ""].join("/")).then(() => "yes", () => "no"));
  expect(reached).toBe("no");
});
test("TC-05: a button that is not there", async ({ page }) => {
  await page.goto("/ui/orders");
  await page.getByRole("button", { name: "Xuất kho" }).click();
  expect(1).toBe(1);
});
test("TC-06: the session ends", async ({ page, context }) => {
  await context.clearCookies();
  await page.goto("/ui/orders");
  await expect(page.locator("#state")).toHaveText("3 đơn");
});
test.describe("signed out", () => {
  test.use({ signedIn: false });
  test("TC-07: a wrong password is refused", async ({ page }) => {
    await page.goto("/");
    await page.getByLabel("Tên đăng nhập").fill("tester");
    await page.getByLabel("Mật khẩu").fill("wrong");
    await page.getByRole("button", { name: "Đăng nhập" }).click();
    await expect(page.getByRole("alert")).toHaveText(/Sai/);
  });
});
`

func TestWebOnTheDemoProject(t *testing.T) {
	r, home := demoApp(t, "v2")
	var cases []WebCase
	want := map[string]string{"TC-01": CasePass, "TC-02": CaseFail, "TC-03": CaseFail, "TC-04": CasePass, "TC-05": CaseBlocked, "TC-06": CaseBlocked, "TC-07": CasePass}
	for id := range want {
		cases = append(cases, webCase(id, func(c *WebCase) { c.Mutates = id == "TC-03" }))
	}
	if rep, err := r.CheckWeb(cases, nil); err != nil || len(rep.Problems) > 0 {
		t.Fatal(rep, err)
	}
	res, err := r.StartWeb(t.Context(), WebOptions{Scripts: packDir(t, map[string]string{"demo.spec.mjs": demoScripts}), Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if res, err = WaitRun(r, res.ID, 2*time.Minute); err != nil || res.Status != RunDone {
		t.Fatal(res, err)
	}
	for _, c := range res.Cases {
		t.Logf("%s %s %s %d files", c.ID, c.Status, c.Reason, len(c.Files))
		if c.Status != want[c.ID] || len(c.Files) == 0 {
			t.Errorf("%+v, want %s", c, want[c.ID])
		}
		for _, f := range c.Files {
			if _, err := os.Stat(r.path("runs", res.ID, f)); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestCaptureOnTheDemoProject(t *testing.T) {
	r, home := demoApp(t, "v2")
	hang := []ScreenState{{Name: "loading", Steps: []string{"hang **/orders"}}, {Name: "gone", Steps: []string{"click #nothing"}}}
	plan, err := r.StartCapture(t.Context(), []Screen{
		{ID: "orders", Title: "Orders", Path: "/ui/orders", States: hang}, screen("search", "/ui/search"), screen("missing", "/ui/nothing"),
		{ID: "login", Title: "Login", Path: "/", Role: "anonymous", States: []ScreenState{{Name: "typed", Steps: []string{"fill [name=username] = demo-pass", "fill [name=password] = demo-pass"}}}},
	}, WebOptions{Home: home})
	if err != nil || len(plan.Problems) > 0 {
		t.Fatal(plan, err)
	}
	res, err := WaitRun(r, plan.Run.ID, 2*time.Minute)
	if err != nil || res.Status != RunDone {
		t.Fatal(res, err)
	}
	for key, want := range map[[2]string]string{
		{"axe:color-contrast", "orders"}: "no", {"dom:unreachable", "orders"}: "yes", {"dom:unreachable", "search"}: "no", {"axe:label", "search"}: "yes", {"dom:title", ""}: "yes",
	} {
		a, _ := auto(t, r, key[0], key[1])
		t.Logf("%v %s %s", key, a.Value, a.Reason)
		if a.Value != want {
			t.Errorf("%v: %q, want %q", key, a.Value, want)
		}
	}
	list, err := r.Screens()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		t.Logf("%s %s %s %v %v", s.ID, s.Status, s.Reason, s.Shots, s.States)
		if s.ID == "missing" && s.Status != CaseBlocked || s.ID == "orders" && (len(s.Shots) != 4 || s.States[1].Status != CaseNotRun) {
			t.Errorf("%+v", s)
		}
		for _, shot := range s.Shots {
			if _, err := os.Stat(r.path("screens", shot.File)); err != nil {
				t.Error(err)
			}
		}
	}
	if dir := os.Getenv("AUDIT_KEEP"); dir != "" {
		if err := copyAll(r.path("screens"), dir); err != nil {
			t.Error(err)
		}
	}
}

func TestPageOnTheDemoProject(t *testing.T) {
	r, home := demoApp(t, "v2")
	plan := PagePlan{Pages: []PageCase{
		{ID: "reports", Path: "/ui/reports", Mode: "cold", Key: true}, {ID: "orders", Path: "/ui/orders", Mode: "warm"},
		{ID: "search", Path: "/ui/search", Mode: "flow", Steps: []string{"fill #code = DS-1001", `click role=button[name="Tìm"]`, "wait text=DS-1002"}},
	}}
	if p, err := r.CheckPagePlan(plan); err != nil || len(p) > 0 {
		t.Fatal(p, err)
	}
	res, err := r.StartPages(t.Context(), WebOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if res, err = WaitRun(r, res.ID, 4*time.Minute); err != nil || res.Status != RunDone {
		t.Fatal(res, err)
	}
	for _, p := range res.Pages {
		t.Logf("%s %s %s %s %v", p.ID, p.Mode, p.Status, p.Reason, p.Samples)
	}
	if p := res.Pages[0]; p.Status != StatusFail || p.Value["LCP"] < 4000 {
		t.Errorf("%+v", p)
	}
	if p := res.Pages[1]; p.Status != StatusPass || p.Value["TTFB"] == 0 {
		t.Errorf("%+v", p)
	}
	if p := res.Pages[2]; p.Status != StatusPass || p.Value["INP"] == 0 {
		t.Errorf("%+v", p)
	}
	m, _ := r.Metrics()
	t.Logf("%+v", m)
}

func TestLoadOnTheDemoProject(t *testing.T) {
	r, home := demoApp(t, "v2")
	limit := 500.0
	r.Criteria.Thresholds.Load = map[string]LoadLimit{"*": {P95Ms: &limit}}
	b, err := r.BuildLoad(LoadPlan{Tests: []LoadTest{{Kind: "load", Users: 5, RampUpSec: 2, HoldSec: 18, ThinkTimeMs: 300}}, Transactions: []Transaction{
		{Name: "Sign in", Method: "POST", Path: "/login", Once: true, Body: `{"username":"{{user}}","password":"{{password}}"}`},
		{Name: "List orders", Method: "GET", Path: "/orders", Assert: Assertion{Contains: "DS-1001"}},
		{Name: "Order", Method: "GET", Path: "/orders/1", Weight: 1},
	}}, t.TempDir())
	if err != nil || len(b.Problems) > 0 {
		t.Fatal(b.Problems, err)
	}
	host, _, _ := r.target("")
	g := LoadGrant{Hosts: []string{host.Host}, MaxUsers: 5, MaxMinutes: 5, Window: "00:00-24:00", Zone: "UTC", Expires: time.Now().Add(time.Hour)}
	p, _, limitTime, reason, err := r.loadJob(LoadOptions{Grant: &g}, func() (string, string, error) {
		doc, err := Doctor(t.Context(), DoctorOptions{Home: home})
		return doc.tool("jmeter").Path, doc.lacks("java", "jmeter"), err
	})
	if err != nil || reason != "" {
		t.Skip(reason, err)
	}
	id, dir, err := r.newRunDir("load")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), limitTime)
	defer cancel()
	res := RunResult{ID: id, Kind: "load", Status: RunDone}
	if err := (&Job{Run: r, Dir: dir, Result: &res, Home: home}).load(ctx, p); err != nil {
		t.Fatal(err)
	}
	got := map[string]TransactionResult{}
	for _, tr := range res.Transactions {
		got[tr.Name] = tr
		t.Logf("%+v", tr)
	}
	if res.Conditions["smoke"] != "đạt" || got["Sign in"].Samples != 5 || got["Order"].Status != StatusPass || got["Order"].ErrorPct != 0 {
		t.Errorf("%+v", res)
	}
	if l := got["List orders"]; l.Status != StatusFail || l.P95Ms < 800 || l.ErrorPct != 0 { // DEF-25
		t.Errorf("%+v", l)
	}
}
