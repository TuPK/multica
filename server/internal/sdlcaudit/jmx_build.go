package sdlcaudit

import (
	"cmp"
	"encoding/xml"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Properties a run sets for a built script. The values in the script are the defaults.
const (
	propScheme   = "audit.scheme"
	propHost     = "audit.host"
	propPort     = "audit.port"
	propUsers    = "audit.users"
	propRampUp   = "audit.ramp_up"
	propDuration = "audit.duration"
	propLoops    = "audit.loops"
	propData     = "audit.data"
	propUser     = "audit.user"
	propPassword = "audit.password"
)

type jmx struct{ strings.Builder }

func (b *jmx) line(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (b *jmx) str(name, value string) {
	b.line(`<stringProp name="%s">%s</stringProp>`, name, escape(value))
}
func (b *jmx) flag(name string, v bool) { b.line(`<boolProp name="%s">%t</boolProp>`, name, v) }

// element writes a test element with its properties and the elements below it.
func (b *jmx) element(gui, class, name string, props, below func()) {
	b.line(`<%s guiclass="%s" testclass="%s" testname="%s" enabled="true">`, class, gui, class, escape(name))
	if props != nil {
		props()
	}
	b.line(`</%s>`, class)
	b.line(`<hashTree>`)
	if below != nil {
		below()
	}
	b.line(`</hashTree>`)
}

// property reads a value from the command line of JMeter.
func property(name, value string) string {
	return "${__P(" + name + "," + strings.ReplaceAll(value, ",", `\,`) + ")}"
}

// Forms of the test account for places that need an escaped value.
const (
	inJSON = ".json"
	inForm = ".form"
)

// jmeterText turns {{name}} into what JMeter reads. form is how the account is escaped.
func jmeterText(s, form string) string {
	return planPlaceholder.ReplaceAllStringFunc(s, func(m string) string {
		switch name := planPlaceholder.FindStringSubmatch(m)[1]; name {
		case "user":
			return "${__P(" + propUser + form + ",)}"
		case "password":
			return "${__P(" + propPassword + form + ",)}"
		default:
			return "${" + name + "}"
		}
	})
}

// contentType is the type of the body when the plan gives none.
func (t Transaction) contentType() (given bool, kind string) {
	for k, v := range t.Headers {
		if strings.EqualFold(k, "Content-Type") {
			return true, v
		}
	}
	body := strings.TrimSpace(t.Body)
	switch {
	case body == "":
		return false, ""
	case strings.HasPrefix(body, "{") && !strings.HasPrefix(body, "{{"), strings.HasPrefix(body, "["):
		return false, "application/json"
	case formBody.MatchString(body):
		return false, "application/x-www-form-urlencoded"
	}
	return false, ""
}

var formBody = regexp.MustCompile(`^[\w.\[\]-]+=[^\s]*$`)

// BuildJMX writes the JMeter 5.6 script of one test. The same plan gives the same bytes.
func BuildJMX(p LoadPlan, t LoadTest, base *url.URL) ([]byte, error) {
	if t.Users < 1 || t.HoldSec < 1 {
		return nil, fmt.Errorf("test %s has no users or no duration", t.Kind)
	}
	loops := "-1"
	if t.Kind == "smoke" {
		loops = "1"
	}
	heaviest := heaviestWeight(p)
	var b jmx
	b.line(`<?xml version="1.0" encoding="UTF-8"?>`)
	b.line(`<jmeterTestPlan version="1.2" properties="5.0" jmeter="%s">`, jmeterVersion)
	b.line(`<hashTree>`)
	b.element("TestPlanGui", "TestPlan", t.ID(), func() {
		b.flag("TestPlan.functional_mode", false)
		b.flag("TestPlan.serialize_threadgroups", false)
		b.line(`<elementProp name="TestPlan.user_defined_variables" elementType="Arguments"><collectionProp name="Arguments.arguments"/></elementProp>`)
	}, func() {
		b.element("ThreadGroupGui", "ThreadGroup", "Users", func() {
			b.str("ThreadGroup.on_sample_error", "continue")
			b.line(`<elementProp name="ThreadGroup.main_controller" elementType="LoopController">`)
			b.flag("LoopController.continue_forever", false)
			b.str("LoopController.loops", property(propLoops, loops))
			b.line(`</elementProp>`)
			b.str("ThreadGroup.num_threads", property(propUsers, strconv.Itoa(t.Users)))
			b.str("ThreadGroup.ramp_time", property(propRampUp, strconv.Itoa(t.RampUpSec)))
			b.flag("ThreadGroup.scheduler", true)
			b.str("ThreadGroup.duration", property(propDuration, strconv.Itoa(t.RampUpSec+t.HoldSec)))
			b.str("ThreadGroup.delay", "0")
			b.flag("ThreadGroup.same_user_on_next_iteration", true)
		}, func() {
			b.element("CookiePanel", "CookieManager", "Cookies", func() {
				b.line(`<collectionProp name="CookieManager.cookies"/>`)
				b.flag("CookieManager.clearEachIteration", false)
			}, nil)
			if p.DataFile != "" {
				b.element("TestBeanGUI", "CSVDataSet", "Data", func() {
					b.str("filename", property(propData, p.DataFile))
					b.str("fileEncoding", "UTF-8")
					b.str("variableNames", "")
					b.flag("ignoreFirstLine", false)
					b.str("delimiter", ",")
					b.flag("quotedData", true)
					b.flag("recycle", true)
					b.flag("stopThread", false)
					b.str("shareMode", "shareMode.all")
				}, nil)
			}
			b.element("UniformRandomTimerGui", "UniformRandomTimer", "Think time", func() {
				b.str("ConstantTimer.delay", strconv.Itoa(t.ThinkTimeMs/2))
				b.str("RandomTimer.range", strconv.Itoa(max(1, t.ThinkTimeMs)))
			}, nil)
			once := func() {
				for _, tr := range p.Transactions {
					if tr.Once {
						b.sampler(tr, base)
					}
				}
			}
			if slices.ContainsFunc(p.Transactions, func(tr Transaction) bool { return tr.Once }) {
				b.element("OnceOnlyControllerGui", "OnceOnlyController", "Once for each user", nil, once)
			}
			for _, tr := range p.Transactions {
				if tr.Once {
					continue
				}
				share := 100 * float64(cmp.Or(tr.Weight, 1)) / float64(heaviest)
				if t.Kind == "smoke" || share >= 100 {
					b.sampler(tr, base)
					continue
				}
				b.element("ThroughputControllerGui", "ThroughputController", "Share of "+tr.Name, func() {
					b.line(`<intProp name="ThroughputController.style">1</intProp>`)
					b.flag("ThroughputController.perThread", false)
					b.line(`<intProp name="ThroughputController.maxThroughput">1</intProp>`)
					b.line(`<FloatProperty><name>ThroughputController.percentThroughput</name><value>%.2f</value><savedValue>0.0</savedValue></FloatProperty>`, share)
				}, func() { b.sampler(tr, base) })
			}
		})
	})
	b.line(`</hashTree>`)
	b.line(`</jmeterTestPlan>`)
	return []byte(b.String()), nil
}

func (b *jmx) sampler(t Transaction, base *url.URL) {
	given, kind := t.contentType()
	form := ""
	if strings.Contains(kind, "json") {
		form = inJSON
	} else if strings.Contains(kind, "urlencoded") {
		form = inForm
	}
	b.element("HttpTestSampleGui", "HTTPSamplerProxy", t.Name, func() {
		b.flag("HTTPSampler.postBodyRaw", t.Body != "")
		b.line(`<elementProp name="HTTPsampler.Arguments" elementType="Arguments"><collectionProp name="Arguments.arguments">`)
		if t.Body != "" {
			b.line(`<elementProp name="" elementType="HTTPArgument">`)
			b.flag("HTTPArgument.always_encode", false)
			b.str("Argument.value", jmeterText(t.Body, form))
			b.str("Argument.metadata", "=")
			b.line(`</elementProp>`)
		}
		b.line(`</collectionProp></elementProp>`)
		b.str("HTTPSampler.domain", property(propHost, base.Hostname()))
		b.str("HTTPSampler.port", property(propPort, base.Port()))
		b.str("HTTPSampler.protocol", property(propScheme, base.Scheme))
		b.str("HTTPSampler.contentEncoding", "UTF-8")
		b.str("HTTPSampler.path", strings.TrimRight(base.Path, "/")+jmeterText(t.Path, inForm))
		b.str("HTTPSampler.method", t.Method)
		b.flag("HTTPSampler.follow_redirects", true)
		b.flag("HTTPSampler.auto_redirects", false)
		b.flag("HTTPSampler.use_keepalive", true)
		b.str("HTTPSampler.connect_timeout", "10000")
		b.str("HTTPSampler.response_timeout", "60000")
	}, func() {
		headers := maps.Clone(t.Headers)
		if headers == nil {
			headers = map[string]string{}
		}
		if !given && kind != "" {
			headers["Content-Type"] = kind
		}
		if len(headers) > 0 {
			b.element("HeaderPanel", "HeaderManager", "Headers", func() {
				b.line(`<collectionProp name="HeaderManager.headers">`)
				for _, k := range slices.Sorted(maps.Keys(headers)) {
					b.line(`<elementProp name="" elementType="Header">`)
					b.str("Header.name", k)
					b.str("Header.value", jmeterText(headers[k], ""))
					b.line(`</elementProp>`)
				}
				b.line(`</collectionProp>`)
			}, nil)
		}
		b.assertion("Status", "Assertion.response_code", 8, strconv.Itoa(cmp.Or(t.Assert.Status, 200)))
		if t.Assert.Contains != "" {
			b.assertion("Content", "Assertion.response_data", 16, jmeterText(t.Assert.Contains, ""))
		}
		for _, e := range t.Extract {
			b.element("JSONPostProcessorGui", "JSONPostProcessor", "Extract "+e.Var, func() {
				b.str("JSONPostProcessor.referenceNames", e.Var)
				b.str("JSONPostProcessor.jsonPathExprs", e.JSONPath)
				b.str("JSONPostProcessor.match_numbers", "1")
				b.str("JSONPostProcessor.defaultValues", "NOT_FOUND")
			}, nil)
		}
	})
}

// assertion compares a field: kind 8 is equal, 16 is a part of the text.
func (b *jmx) assertion(name, field string, kind int, want string) {
	b.element("AssertionGui", "ResponseAssertion", name, func() {
		b.line(`<collectionProp name="Asserion.test_strings">`) // JMeter's own spelling
		b.str("0", want)
		b.line(`</collectionProp>`)
		b.str("Assertion.test_field", field)
		b.flag("Assertion.assume_success", field == "Assertion.response_code")
		b.line(`<intProp name="Assertion.test_type">%d</intProp>`, kind)
	}, nil)
}
