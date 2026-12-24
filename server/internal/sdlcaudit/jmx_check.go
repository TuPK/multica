package sdlcaudit

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const jmxFile = "jmx.json"

type JMXProblem struct {
	Code    string `json:"code"`
	Element string `json:"element"`
	Message string `json:"message"`
}

// jmxCodes are the problems CheckJMX knows. Each is also a source of automatic answers.
var jmxCodes = []string{"hardcoded_data", "hardcoded_credential", "no_assertion", "missing_correlation", "heavy_listener", "bad_ramp_up", "no_think_time",
	"not_parameterised", "host_not_allowed", "no_duration_limit", "no_timeout"}

func init() {
	for _, code := range jmxCodes {
		RegisterAuto("jmx:"+code, func(r *Run, _ ChecklistItem, _ string) (Answer, bool) { return r.jmxAnswer(code) })
	}
}

type jmxNode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Text    string     `xml:",chardata"`
	Kids    []jmxNode  `xml:",any"`
}

func (n jmxNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// prop returns a property of the element, also from an element inside it.
func (n jmxNode) prop(name string) string {
	for _, k := range n.Kids {
		if k.attr("name") == name && len(k.Kids) == 0 {
			return strings.TrimSpace(k.Text)
		}
	}
	for _, k := range n.Kids {
		if v := k.prop(name); v != "" {
			return v
		}
	}
	return ""
}

func (n jmxNode) each(f func(jmxNode)) {
	f(n)
	for _, k := range n.Kids {
		k.each(f)
	}
}

// testElement is an element with what lies below and above it.
type testElement struct {
	jmxNode
	below []testElement
}

// elements pairs each element of a hashTree with the hashTree that follows it. Disabled
// elements do nothing in a run and are left out.
func elements(tree jmxNode) []testElement {
	var out []testElement
	for i := 0; i < len(tree.Kids); i++ {
		e := testElement{jmxNode: tree.Kids[i]}
		if i+1 < len(tree.Kids) && tree.Kids[i+1].XMLName.Local == "hashTree" {
			i++
			e.below = elements(tree.Kids[i])
		}
		if e.attr("enabled") != "false" {
			out = append(out, e)
		}
	}
	return out
}

var (
	jmxProperty    = regexp.MustCompile(`\$\{__(?:P|property)\(([^,)]*)(?:,([^)]*))?\)\}`)
	jmxVariable    = regexp.MustCompile(`\$\{([\w.-]+)\}`)
	hardCredential = regexp.MustCompile(`(?i)["']?(?:password|passwd|pwd|secret|token|api_?key)["']?\s*[:=]\s*["']?[^\s"'${}&]{3,}|\b(?:Bearer|Basic)\s+[A-Za-z0-9+/_.=-]{12,}`)
	sessionValue   = regexp.MustCompile(`(?i)(?:jsessionid|phpsessid|asp\.net_sessionid|csrf|xsrf|__viewstate|__requestverificationtoken|session_?id|authenticity_token)[\w-]*["']?\s*[:=]\s*["']?[^\s"'${}&;]{6,}|\beyJ[\w-]{10,}\.eyJ`)
	secretField    = regexp.MustCompile(`(?i)^(?:password|passwd|pwd|secret|token|api_?key|access_?token)$`)
	sessionField   = regexp.MustCompile(`(?i)(?:jsessionid|csrf|xsrf|__viewstate|__requestverificationtoken|^session_?id$|authenticity_token)`)
	heavyListeners = []string{"ViewResultsFullVisualizer", "GraphVisualizer", "TableVisualizer", "StatGraphVisualizer", "RespTimeGraphVisualizer", "AssertionVisualizer", "MailerVisualizer", "ViewResultsFullVisualizerGui"}
)

// CheckJMX names what makes a load script give wrong numbers or reach a wrong host.
func CheckJMX(raw []byte, allowed []string) []JMXProblem {
	out := []JMXProblem{}
	add := func(code, element, format string, a ...any) {
		p := JMXProblem{code, element, fmt.Sprintf(format, a...)}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	var root jmxNode
	if err := xml.NewDecoder(bytes.NewReader(raw)).Decode(&root); err != nil || root.XMLName.Local != "jmeterTestPlan" {
		add("not_jmx", "", "the file is not a JMeter script")
		return out
	}
	vars := map[string]string{}
	root.each(func(n jmxNode) {
		if strings.HasSuffix(n.attr("elementType"), "Argument") {
			if name := n.prop("Argument.name"); name != "" && n.attr("elementType") == "Argument" {
				vars[name] = n.prop("Argument.value")
			}
		}
	})
	// resolve gives the value a script has when nothing is passed to it.
	resolve := func(s string) string {
		for range 5 {
			next := jmxProperty.ReplaceAllString(s, "$2")
			next = jmxVariable.ReplaceAllStringFunc(next, func(m string) string {
				if v, ok := vars[jmxVariable.FindStringSubmatch(m)[1]]; ok {
					return v
				}
				return m
			})
			if next == s {
				break
			}
			s = next
		}
		return s
	}
	parameter := func(s string) bool { return strings.Contains(s, "${__P(") || strings.Contains(s, "${__property(") }
	passed := func(s string) bool { // also through a variable
		if parameter(s) {
			return true
		}
		m := jmxVariable.FindStringSubmatch(s)
		return m != nil && parameter(vars[m[1]])
	}

	allowedHost := func(host, port, scheme string) bool {
		u := url.URL{Scheme: map[bool]string{true: "https", false: "http"}[scheme == "https"], Host: strings.ToLower(host)}
		if port != "" {
			u.Host += ":" + port
		}
		return slices.ContainsFunc(allowed, func(a string) bool {
			o := url.URL{Scheme: u.Scheme, Host: strings.ToLower(a)}
			return hostPort(&o) == hostPort(&u)
		})
	}
	var defaults jmxNode // HTTP Request Defaults
	samplers := 0

	var walk func(list []testElement, asserted, timed bool)
	walk = func(list []testElement, asserted, timed bool) {
		for _, e := range list {
			class := e.XMLName.Local
			asserted = asserted || strings.HasSuffix(class, "Assertion")
			timed = timed || strings.HasSuffix(class, "Timer")
			if class == "ConfigTestElement" && e.attr("guiclass") == "HttpDefaultsGui" {
				defaults = e.jmxNode
			}
		}
		for _, e := range list {
			class, name := e.XMLName.Local, e.attr("testname")
			switch {
			case strings.HasSuffix(class, "ThreadGroup"):
				users, _ := strconv.Atoi(resolve(e.prop("ThreadGroup.num_threads")))
				ramp, _ := strconv.Atoi(resolve(e.prop("ThreadGroup.ramp_time")))
				if users >= 5 && ramp*10 < users {
					add("bad_ramp_up", name, "%d users start within %d seconds", users, ramp)
				}
				loops := resolve(e.prop("LoopController.loops"))
				limited := resolve(e.prop("ThreadGroup.scheduler")) == "true" && resolve(e.prop("ThreadGroup.duration")) != ""
				if !limited && (loops == "-1" || e.prop("LoopController.continue_forever") == "true") {
					add("no_duration_limit", name, "the group runs without an end")
				}
				if class == "ThreadGroup" {
					for prop, what := range map[string]string{"ThreadGroup.num_threads": "the number of users"} {
						if v := e.prop(prop); v != "" && !passed(v) {
							add("not_parameterised", name, "%s is written into the script: %s", what, v)
						}
					}
					if v := e.prop("ThreadGroup.duration"); limited && !passed(v) {
						add("not_parameterised", name, "the duration is written into the script: %s", v)
					}
				}
			case class == "ResultCollector" && slices.Contains(heavyListeners, e.attr("guiclass")):
				add("heavy_listener", name, "the listener keeps every answer in memory")
			case class == "HeaderManager":
				e.each(func(n jmxNode) {
					if n.attr("elementType") != "Header" {
						return
					}
					line := n.prop("Header.name") + ": " + n.prop("Header.value")
					if hardCredential.MatchString(line) || strings.EqualFold(n.prop("Header.name"), "Authorization") && !strings.Contains(n.prop("Header.value"), "${") {
						add("hardcoded_credential", name, "header %s", n.prop("Header.name"))
					}
					if sessionValue.MatchString(line) {
						add("missing_correlation", name, "header %s holds the value of a recorded session", n.prop("Header.name"))
					}
				})
			case class == "HTTPSamplerProxy" || class == "HTTPSampler2" || class == "HTTPSampler":
				samplers++
				var inScope, waits bool
				for _, b := range e.below {
					inScope = inScope || strings.HasSuffix(b.XMLName.Local, "Assertion")
					waits = waits || strings.HasSuffix(b.XMLName.Local, "Timer")
				}
				if !asserted && !inScope {
					add("no_assertion", name, "nothing checks the answer")
				}
				if !timed && !waits {
					add("no_think_time", name, "there is no pause before the request")
				}
				if e.prop("HTTPSampler.response_timeout") == "" && defaults.prop("HTTPSampler.response_timeout") == "" {
					add("no_timeout", name, "the request waits for an answer without a limit")
				}
				host := e.prop("HTTPSampler.domain")
				if host == "" {
					host = defaults.prop("HTTPSampler.domain")
				}
				port, scheme := e.prop("HTTPSampler.port"), e.prop("HTTPSampler.protocol")
				if port == "" {
					port = defaults.prop("HTTPSampler.port")
				}
				if scheme == "" {
					scheme = defaults.prop("HTTPSampler.protocol")
				}
				if u, err := url.Parse(resolve(e.prop("HTTPSampler.path"))); err == nil && u.Host != "" {
					host, port, scheme = u.Hostname(), u.Port(), u.Scheme
				}
				if host != "" && !passed(host) {
					add("not_parameterised", name, "the host is written into the script: %s", resolve(host))
				}
				if h := resolve(host); h != "" && !allowedHost(h, resolve(port), resolve(scheme)) {
					add("host_not_allowed", name, "%s is not an allowed host", h)
				}
				method := strings.ToUpper(e.prop("HTTPSampler.method"))
				e.each(func(n jmxNode) {
					if n.attr("elementType") != "HTTPArgument" {
						return
					}
					field, value := n.prop("Argument.name"), n.prop("Argument.value")
					if value == "" {
						return
					}
					literal := !strings.Contains(value, "${")
					if hardCredential.MatchString(value) || secretField.MatchString(field) && literal {
						add("hardcoded_credential", name, "a password or token is written into the request")
					}
					if sessionValue.MatchString(value) || sessionField.MatchString(field) && literal {
						add("missing_correlation", name, "the request sends the value of a recorded session")
					}
					if literal && (method == "POST" || method == "PUT" || method == "PATCH") {
						add("hardcoded_data", name, "every user sends the same data")
					}
				})
			}
			walk(e.below, asserted, timed)
		}
	}
	for _, k := range root.Kids {
		if k.XMLName.Local == "hashTree" {
			walk(elements(k), false, false)
		}
	}
	if samplers == 0 {
		add("not_jmx", "", "the script sends no HTTP request")
	}
	slices.SortStableFunc(out, func(a, b JMXProblem) int { return strings.Compare(a.Code, b.Code) })
	return out
}

// CheckedJMX is one script the project handed in.
type CheckedJMX struct {
	File     string       `json:"file"`
	Problems []JMXProblem `json:"problems"`
}

// CheckLoadScripts checks scripts of the project and stores the result for the checklist.
func (r *Run) CheckLoadScripts(files []string) ([]CheckedJMX, error) {
	_, allowed, _ := r.target("")
	var out []CheckedJMX
	if err := readJSON(r.path("plans", jmxFile), &out); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	audit, err := filepath.Abs(r.Dir)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(f)
		if abs, err := filepath.Abs(f); err == nil {
			if rel, err := filepath.Rel(audit, abs); err == nil && filepath.IsLocal(rel) {
				name = filepath.ToSlash(rel)
			}
		}
		out = slices.DeleteFunc(out, func(c CheckedJMX) bool { return c.File == name })
		out = append(out, CheckedJMX{File: name, Problems: CheckJMX(raw, allowed)})
	}
	return out, writeJSON(r.path("plans", jmxFile), out)
}

func (r *Run) jmxAnswer(code string) (Answer, bool) {
	var list []CheckedJMX
	if readJSON(r.path("plans", jmxFile), &list) != nil || len(list) == 0 {
		return Answer{}, false
	}
	a := Answer{Value: "yes", Where: list[0].File}
	var bad []string
	for _, c := range list {
		first := true
		for _, p := range c.Problems {
			if p.Code == "not_jmx" {
				return Answer{}, false
			}
			if p.Code != code {
				continue
			}
			bad = append(bad, strings.TrimSpace(p.Element+": "+p.Message))
			if first {
				a.Evidence = append(a.Evidence, Evidence{Type: "code", Path: c.File})
				first = false
			}
		}
	}
	if len(bad) > 0 {
		a.Value, a.Reason, a.Where = "no", some(bad), a.Evidence[0].Path
	}
	return a, true
}
