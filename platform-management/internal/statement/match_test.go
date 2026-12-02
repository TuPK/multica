package statement

import "testing"

func TestMatchLists(t *testing.T) {
	txns := []Txn{
		{Line: 2, Day: "2025-03-01", Amount: 1000, Code: "MULAAAAAAAA"}, // paid order: fine
		{Line: 3, Day: "2025-03-01", Amount: 2000, Code: "MULBBBBBBBB"}, // notice only: fine
		{Line: 4, Day: "2025-03-01", Amount: 3000, Code: "MULCCCCCCCC"}, // nothing: list a
		{Line: 5, Day: "2025-03-02", Amount: 4000, Code: "MULDDDDDDDD"}, // pending, same amount: list b (and a)
		{Line: 6, Day: "2025-03-02", Amount: 5000, Code: "MULEEEEEEEE"}, // pending, other amount: not b
		{Line: 7, Day: "2025-03-02", Amount: 700},                       // no code
		{Line: 8, Day: "2025-02-27", Amount: 9000, Code: "MULFFFFFFFF"}, // out of range
	}
	orders := []Order{
		{Code: "MULAAAAAAAA", Amount: 1000, Status: "paid", Paid: true, PaidOn: "2025-03-01"},
		{Code: "MULDDDDDDDD", Amount: 4000, Status: "pending"},
		{Code: "MULEEEEEEEE", Amount: 6000, Status: "pending"},
	}
	notices := []Notice{{Code: "MULBBBBBBBB", Amount: 2000, ReceivedOn: "2025-03-01"}}
	rep := Match(txns, orders, notices, "2025-03-01", "2025-03-03")

	if len(rep.Unmatched) != 3 || rep.Unmatched[0].Code != "MULCCCCCCCC" || Sum(rep.Unmatched) != 3000+4000+5000 {
		t.Errorf("unmatched: %+v", rep.Unmatched)
	}
	if len(rep.StuckPending) != 1 || rep.StuckPending[0].Order.Code != "MULDDDDDDDD" {
		t.Errorf("stuck: %+v", rep.StuckPending)
	}
	// 03-01: statement 6000, notices 2000, paid 1000. 03-02: statement 9700, others 0.
	if len(rep.Days) != 2 || rep.Days[0] != (DayTotals{"2025-03-01", 6000, 2000, 1000}) || rep.Days[1].Statement != 9700 {
		t.Errorf("days: %+v", rep.Days)
	}
}

func TestMatchEqualDayNotListed(t *testing.T) {
	txns := []Txn{{Day: "2025-03-01", Amount: 1000, Code: "MULAAAAAAAA"}}
	orders := []Order{{Code: "MULAAAAAAAA", Amount: 1000, Status: "paid", Paid: true, PaidOn: "2025-03-01"}}
	notices := []Notice{{Code: "MULAAAAAAAA", Amount: 1000, ReceivedOn: "2025-03-01"}}
	rep := Match(txns, orders, notices, "2025-03-01", "2025-03-01")
	if len(rep.Days) != 0 || len(rep.Unmatched) != 0 || len(rep.StuckPending) != 0 {
		t.Errorf("%+v", rep)
	}
}
