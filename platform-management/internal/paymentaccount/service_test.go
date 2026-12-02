package paymentaccount

import (
	"fmt"
	"strings"
	"testing"
)

func validNew() NewAccount {
	return NewAccount{
		BankBIN: "970400", BankShortName: "Fakebank", AccountNumber: sampleNumber,
		AccountName: sampleName, Currency: "VND", ChangeReason: "first collection account",
	}
}

func TestCheckNewAcceptsAndNormalizes(t *testing.T) {
	in := validNew()
	in.AccountNumber = "  " + sampleNumber + " "
	got, e := CheckNew(in)
	if e != nil {
		t.Fatalf("valid input refused: %v", e)
	}
	if got.Currency != "vnd" || got.AccountNumber != sampleNumber {
		t.Fatalf("not normalized: currency %q, number length %d", got.Currency, len(got.AccountNumber))
	}
}

func TestCheckNewRefusesBadInputWithoutEchoingIt(t *testing.T) {
	for name, mutate := range map[string]func(*NewAccount){
		"bin letters":      func(a *NewAccount) { a.BankBIN = "97O400" },
		"bin short":        func(a *NewAccount) { a.BankBIN = "9704" },
		"bank name empty":  func(a *NewAccount) { a.BankShortName = " " },
		"number short":     func(a *NewAccount) { a.AccountNumber = "12345" },
		"number symbols":   func(a *NewAccount) { a.AccountNumber = "1234-5678-90" },
		"number too long":  func(a *NewAccount) { a.AccountNumber = strings.Repeat("1", 31) },
		"name empty":       func(a *NewAccount) { a.AccountName = "" },
		"name control":     func(a *NewAccount) { a.AccountName = "A\x00B" },
		"currency unknown": func(a *NewAccount) { a.Currency = "xyz" },
		"reason missing":   func(a *NewAccount) { a.ChangeReason = "  " },
		"reason has number": func(a *NewAccount) {
			a.ChangeReason = "moved to account " + sampleNumber
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := validNew()
			mutate(&in)
			_, e := CheckNew(in)
			if e == nil || e.Status != 400 {
				t.Fatalf("got %v, want a 400 refusal", e)
			}
			for _, leaked := range []string{sampleNumber, sampleName} {
				if strings.Contains(e.Message, leaked) {
					t.Fatalf("the message shows %q: %s", leaked, e.Message)
				}
			}
		})
	}
}

// The input holds the whole number, so no formatting verb may print it.
func TestNewAccountPrintsNoValue(t *testing.T) {
	in := validNew()
	for _, got := range []string{in.String(), in.GoString(), sprintAll(in), sprintAll(&in)} {
		if strings.Contains(got, sampleNumber) || strings.Contains(got, sampleName) {
			t.Fatalf("NewAccount prints a value: %s", got)
		}
	}
}

func sprintAll(v any) string {
	return strings.Join([]string{fmt.Sprintf("%v", v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v), fmt.Sprintf("%s", v)}, "|")
}
