package statement

import (
	"os"
	"strings"
	"testing"
)

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]int64{
		"1,234,500": 1234500, "1.234.500": 1234500, "1.234.500,00": 1234500, "1,234,500.00": 1234500,
		"1234500": 1234500, "1234500.00": 1234500, "500,000": 500000, "-300000": -300000, " 2 000 ": 2000,
	} {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "1.234,50", "-"} {
		if _, err := ParseAmount(in); err == nil {
			t.Errorf("ParseAmount(%q) succeeded", in)
		}
	}
}

func TestParseDefaultColumns(t *testing.T) {
	f, err := os.Open("testdata/sample.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := Parse(f, DefaultColumns, ',')
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Txns) != 4 || res.Outgoing != 1 {
		t.Fatalf("txns=%d outgoing=%d", len(res.Txns), res.Outgoing)
	}
	if res.Txns[0].Code != "MULABCDEFGH" || res.Txns[0].Amount != 1234500 || res.Txns[0].Day != "2025-03-01" {
		t.Errorf("row 0: %+v", res.Txns[0])
	}
	if res.Txns[1].Code != "MULJKMNPQRS" {
		t.Errorf("hyphen and case not accepted: %+v", res.Txns[1])
	}
	if res.Txns[2].Code != "" || res.Txns[2].Amount != 2000000 {
		t.Errorf("row 2: %+v", res.Txns[2])
	}
	if res.Txns[0].Line != 2 {
		t.Errorf("line = %d", res.Txns[0].Line)
	}
}

func TestParseCustomColumns(t *testing.T) {
	f, err := os.Open("testdata/custom.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := Parse(f, Columns{Date: "Ngay", Amount: "So tien", Description: "Noi dung", Reference: "Ma GD"}, ';')
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Txns) != 1 || res.Txns[0].Amount != 1234500 || res.Txns[0].Day != "2025-03-01" {
		t.Fatalf("%+v", res.Txns)
	}
}

func TestParseReportsLineNumbers(t *testing.T) {
	in := "date,amount,description,reference\n2025-03-01,1000,ok,r\n2025-03-01,1000\n2025-03-02,abc,x,y\n"
	_, err := Parse(strings.NewReader(in), DefaultColumns, ',')
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"dòng 3: thiếu cột", "dòng 4:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestParseMissingHeader(t *testing.T) {
	_, err := Parse(strings.NewReader("date,amount\n"), DefaultColumns, ',')
	if err == nil || !strings.Contains(err.Error(), `"description"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestMask(t *testing.T) {
	if got := Mask("CK tu 1234500067 so tien 500000 va 12345"); got != "CK tu ****0067 so tien ****0000 va 12345" {
		// A six-digit run is also masked by the rule; only amounts in the
		// description are affected, never the Amount field.
		t.Errorf("Mask = %q", got)
	}
	f, _ := os.Open("testdata/sample.csv")
	defer f.Close()
	res, _ := Parse(f, DefaultColumns, ',')
	if strings.Contains(res.Txns[0].Description, "1234500067") || !strings.Contains(res.Txns[0].Description, "0067") {
		t.Errorf("description not masked: %q", res.Txns[0].Description)
	}
	if res.Txns[0].Amount != 1234500 {
		t.Errorf("amount changed: %d", res.Txns[0].Amount)
	}
}
