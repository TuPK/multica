package sdlcaudit

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func orderPlan() LoadPlan {
	return LoadPlan{TargetUsers: 100, DataFile: "d.csv", Tests: []LoadTest{{Kind: "load"}}, Transactions: []Transaction{
		{Name: "Sign in", Method: "POST", Path: "/login", Once: true, Body: `{"username":"{{user}}","password":"{{password}}"}`, Extract: []Extract{{Var: "token", JSONPath: "$.token"}}},
		{Name: "List", Class: "simple", Method: "GET", Path: "/orders", Weight: 3, Headers: map[string]string{"Authorization": "Bearer {{token}}"}},
		{Name: "Create", Method: "POST", Path: "/orders?a=1&b=2", Weight: 1, Body: `{"code":"{{code}}","note":"a < b & \"c\""}`, Assert: Assertion{Status: 201, Contains: "{{code}}"}},
	}}
}

var shopURL = &url.URL{Scheme: "http", Host: "shop.test"}

func builtJMX(t *testing.T, kind string) []byte {
	t.Helper()
	raw, err := BuildJMX(orderPlan(), LoadTest{Kind: kind, Users: 20, RampUpSec: 20, HoldSec: 60, ThinkTimeMs: 1000}, shopURL)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBuildJMXIsDeterministic(t *testing.T) {
	if !bytes.Equal(builtJMX(t, "load"), builtJMX(t, "load")) {
		t.Error("two builds differ")
	}
}

func TestBuildJMXEscapesXML(t *testing.T) {
	raw := builtJMX(t, "load")
	for d := xml.NewDecoder(bytes.NewReader(raw)); ; {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	var root jmxNode
	if err := xml.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	found := false
	root.each(func(n jmxNode) {
		found = found || strings.TrimSpace(n.Text) == `{"code":"${code}","note":"a < b & \"c\""}`
	})
	if !found {
		t.Error("the body changed")
	}
}

func TestBuiltJMXPassesItsOwnCheck(t *testing.T) {
	for _, kind := range []string{"load", "smoke"} {
		if p := CheckJMX(builtJMX(t, kind), []string{"shop.test"}); len(p) != 0 {
			t.Errorf("%s: %+v", kind, p)
		}
	}
}

func TestBuildJMXAlwaysSetsADurationLimit(t *testing.T) {
	if _, err := BuildJMX(orderPlan(), LoadTest{Kind: "load", Users: 5}, shopURL); err == nil {
		t.Error("a test without a duration was built")
	}
	if !strings.Contains(string(builtJMX(t, "load")), "${__P(audit.duration,80)}") {
		t.Error("the duration is not in the script")
	}
}

func TestCheckLoadPlanNamesEachProblem(t *testing.T) {
	if p := CheckLoadPlan(orderPlan(), []string{"code"}); len(p) != 0 {
		t.Errorf("%q", p)
	}
	for want, edit := range map[string]func(*LoadPlan){
		"{{code}} is no column":  func(p *LoadPlan) { p.Transactions[1].Path = "/orders/{{code2}}{{code}}"; p.Transactions[2].Body = "" },
		"{{token}} is no column": func(p *LoadPlan) { p.Transactions[0].Extract = nil },
		"which runs less often": func(p *LoadPlan) {
			p.Transactions[2].Extract = []Extract{{Var: "id", JSONPath: "$.id"}}
			p.Transactions = append(p.Transactions, Transaction{Name: "One", Method: "GET", Path: "/orders/{{id}}"})
		},
		"no tests":                func(p *LoadPlan) { p.Tests = nil },
		"kind":                    func(p *LoadPlan) { p.Tests[0].Kind = "chaos" },
		"must start with /":       func(p *LoadPlan) { p.Transactions[1].Path = "https://evil.test/" },
		"password or token":       func(p *LoadPlan) { p.Transactions[0].Body = `{"password":"hunter22"}` },
		"instead of ${":           func(p *LoadPlan) { p.Transactions[1].Path = "/${x}" },
		"a name of its own":       func(p *LoadPlan) { p.Transactions[1].Name = "Create" },
		"besides those with once": func(p *LoadPlan) { p.Transactions = p.Transactions[:1] },
	} {
		p := orderPlan()
		edit(&p)
		columns := []string{"code"}
		if strings.Contains(want, "code") {
			columns = nil
			p.Transactions[2].Assert.Contains = ""
		}
		if got := CheckLoadPlan(p, columns); !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("%s: %q", want, got)
		}
	}
}

// script is a JMeter file with one request; the arguments replace parts of a good one.
func script(edits ...string) []byte {
	s := `<jmeterTestPlan version="1.2"><hashTree><TestPlan testname="p"><elementProp name="TestPlan.user_defined_variables" elementType="Arguments"><collectionProp name="Arguments.arguments">
<elementProp name="HOST" elementType="Argument"><stringProp name="Argument.name">HOST</stringProp><stringProp name="Argument.value">${__P(host,shop.test)}</stringProp></elementProp>
</collectionProp></elementProp></TestPlan><hashTree>
<ThreadGroup testname="g" enabled="true"><stringProp name="ThreadGroup.num_threads">${__P(users,50)}</stringProp><stringProp name="ThreadGroup.ramp_time">50</stringProp>
<elementProp name="ThreadGroup.main_controller" elementType="LoopController"><stringProp name="LoopController.loops">-1</stringProp></elementProp>
<boolProp name="ThreadGroup.scheduler">true</boolProp><stringProp name="ThreadGroup.duration">${__P(d,60)}</stringProp></ThreadGroup><hashTree>
<ConstantTimer testname="t" enabled="true"/><hashTree/>
<HTTPSamplerProxy testname="r" enabled="true"><stringProp name="HTTPSampler.domain">${HOST}</stringProp><stringProp name="HTTPSampler.path">/orders</stringProp><stringProp name="HTTPSampler.method">POST</stringProp>
<stringProp name="HTTPSampler.response_timeout">5000</stringProp><elementProp name="HTTPsampler.Arguments" elementType="Arguments"><collectionProp name="Arguments.arguments"><elementProp name="" elementType="HTTPArgument"><stringProp name="Argument.value">BODY${code}</stringProp></elementProp></collectionProp></elementProp></HTTPSamplerProxy><hashTree>
<ResponseAssertion testname="a" enabled="true"/><hashTree/><HeaderManager testname="h" enabled="true"><collectionProp name="HeaderManager.headers"><elementProp name="" elementType="Header"><stringProp name="Header.name">X</stringProp><stringProp name="Header.value">HEADER</stringProp></elementProp></collectionProp></HeaderManager><hashTree/>
</hashTree><ResultCollector guiclass="SimpleDataWriter" testname="l" enabled="true"/><hashTree/></hashTree></hashTree></hashTree></jmeterTestPlan>`
	return []byte(strings.NewReplacer(edits...).Replace(s))
}

func codes(raw []byte) []string {
	out := []string{}
	for _, p := range CheckJMX(raw, []string{"shop.test"}) {
		out = append(out, p.Code)
	}
	return slices.Compact(out)
}

func TestCheckJMXFindsEachProblem(t *testing.T) {
	if c := codes(script()); len(c) != 0 {
		t.Fatalf("%q", c)
	}
	for want, edits := range map[string][]string{
		"hardcoded_data":       {"BODY${code}", `{"code":"A1"}`},
		"hardcoded_credential": {"BODY${code}", `{"password":"hunter22","code":"${code}"}`},
		"no_assertion":         {`testname="a" enabled="true"`, `testname="a" enabled="false"`},
		"missing_correlation":  {"HEADER", "JSESSIONID=AB12CD34EF56"},
		"heavy_listener":       {"SimpleDataWriter", "ViewResultsFullVisualizer"},
		"bad_ramp_up":          {`ramp_time">50<`, `ramp_time">1<`},
		"no_think_time":        {`<ConstantTimer testname="t" enabled="true"/><hashTree/>`, ""},
		"not_parameterised":    {"${__P(users,50)}", "50"},
		"host_not_allowed":     {"host,shop.test", "host,evil.test"},
		"no_duration_limit":    {`scheduler">true`, `scheduler">false`},
		"no_timeout":           {"HTTPSampler.response_timeout", "x"},
		"not_jmx":              {"HTTPSamplerProxy", "JDBCSampler"},
	} {
		if c := codes(script(edits...)); !slices.Equal(c, []string{want}) {
			t.Errorf("%s: %q", want, c)
		}
	}
	if c := codes([]byte("export default function () {}")); !slices.Equal(c, []string{"not_jmx"}) {
		t.Errorf("%q", c)
	}
}

func TestCheckJMXFindsHostsInVariables(t *testing.T) {
	for _, edits := range [][]string{{"${__P(host,shop.test)}", "evil.test"}, {"shop.test)}", "shop.test.evil.io)}"}, {">/orders<", ">https://evil.test/x<"}} {
		if c := codes(script(edits...)); !slices.Contains(c, "host_not_allowed") {
			t.Errorf("%q: %q", edits, c)
		}
	}
}

func TestLoadScriptAnswers(t *testing.T) {
	r := emptyRun(t)
	r.State.Profile.Environment.BaseURL = "http://shop.test"
	if _, ok := auto(t, r, "jmx:bad_ramp_up", ""); ok {
		t.Error("a question about scripts was answered without a script")
	}
	dir := packDir(t, map[string]string{"good.jmx": string(script()), "bad.jmx": string(script(`ramp_time">50<`, `ramp_time">0<`))})
	if _, err := r.CheckLoadScripts([]string{dir + "/good.jmx", dir + "/bad.jmx"}); err != nil {
		t.Fatal(err)
	}
	if a, ok := auto(t, r, "jmx:bad_ramp_up", ""); !ok || a.Value != "no" || a.Where != "bad.jmx" {
		t.Errorf("%+v", a)
	}
	if a, ok := auto(t, r, "jmx:no_assertion", ""); !ok || a.Value != "yes" {
		t.Errorf("%+v", a)
	}
	for _, l := range r.Criteria.Checklists {
		for _, q := range l.Items {
			if _, ok := autoSource(q.Auto); !ok && strings.HasPrefix(q.Auto, "jmx:") {
				t.Errorf("%s: nothing answers %s", q.ID, q.Auto)
			}
		}
	}
}

func auto(t *testing.T, r *Run, key, subject string) (Answer, bool) {
	t.Helper()
	source, ok := autoSource(key)
	if !ok {
		t.Fatalf("nothing answers %s", key)
	}
	return source(r, ChecklistItem{Auto: key}, subject)
}
