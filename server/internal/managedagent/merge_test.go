package managedagent

import "testing"

type usageRow struct {
	Date   string
	Model  string
	Tokens int64
	Tasks  int32
}

func sumUsage(dst *usageRow, src usageRow) {
	dst.Tokens += src.Tokens
	dst.Tasks += src.Tasks
}

func TestMergeRowsFoldsEqualKeysInFirstSeenOrder(t *testing.T) {
	rows := []usageRow{
		{Date: "2025-03-01", Model: "", Tokens: 10, Tasks: 1},
		{Date: "2025-03-02", Model: "", Tokens: 5, Tasks: 2},
		{Date: "2025-03-01", Model: "", Tokens: 7, Tasks: 3},
	}

	got := MergeRows(rows, func(r usageRow) string { return r.Date + "|" + r.Model }, sumUsage)

	want := []usageRow{
		{Date: "2025-03-01", Model: "", Tokens: 17, Tasks: 4},
		{Date: "2025-03-02", Model: "", Tokens: 5, Tasks: 2},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestMergeRowsKeepsRowsWithDifferentKeys(t *testing.T) {
	rows := []usageRow{
		{Date: "2025-03-01", Model: "a", Tokens: 1},
		{Date: "2025-03-01", Model: "b", Tokens: 2},
	}

	got := MergeRows(rows, func(r usageRow) string { return r.Date + "|" + r.Model }, sumUsage)

	if len(got) != 2 || got[0].Tokens != 1 || got[1].Tokens != 2 {
		t.Fatalf("distinct models must stay distinct: %#v", got)
	}
}

func TestMergeRowsDoesNotMutateInput(t *testing.T) {
	rows := []usageRow{
		{Date: "d", Tokens: 1},
		{Date: "d", Tokens: 2},
	}
	MergeRows(rows, func(r usageRow) string { return r.Date }, sumUsage)
	if rows[0].Tokens != 1 {
		t.Fatalf("input row was modified: %#v", rows[0])
	}
}

func TestMergeRowsEmpty(t *testing.T) {
	got := MergeRows([]usageRow(nil), func(r usageRow) string { return r.Date }, sumUsage)
	if len(got) != 0 {
		t.Fatalf("got %#v, want empty", got)
	}
}

type modelUsageRow struct {
	Agent  string
	Model  string
	Tokens int64
}

func TestMaskModelsBlanksSelectedRowsAndFoldsThemTogether(t *testing.T) {
	rows := []modelUsageRow{
		{Agent: "managed", Model: "secret-model-a", Tokens: 3},
		{Agent: "managed", Model: "secret-model-b", Tokens: 4},
		{Agent: "plain", Model: "public-model", Tokens: 5},
	}
	hide := func(r modelUsageRow) bool { return r.Agent == "managed" }
	blank := func(r *modelUsageRow) { r.Model = "" }
	key := func(r modelUsageRow) string { return r.Agent + "|" + r.Model }
	merge := func(dst *modelUsageRow, src modelUsageRow) { dst.Tokens += src.Tokens }

	got := MaskModels(rows, hide, blank, key, merge)

	want := []modelUsageRow{
		{Agent: "managed", Model: "", Tokens: 7},
		{Agent: "plain", Model: "public-model", Tokens: 5},
	}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %#v, want %#v", i, got[i], want[i])
		}
	}
	if rows[0].Model != "secret-model-a" {
		t.Fatalf("MaskModels must not modify its input: %#v", rows[0])
	}
}

func TestMaskModelsWithNothingHiddenKeepsRows(t *testing.T) {
	rows := []modelUsageRow{{Agent: "a", Model: "m1", Tokens: 1}, {Agent: "a", Model: "m2", Tokens: 2}}
	got := MaskModels(rows,
		func(modelUsageRow) bool { return false },
		func(r *modelUsageRow) { r.Model = "" },
		func(r modelUsageRow) string { return r.Agent + "|" + r.Model },
		func(dst *modelUsageRow, src modelUsageRow) { dst.Tokens += src.Tokens })
	if len(got) != 2 || got[0].Model != "m1" || got[1].Model != "m2" {
		t.Fatalf("unhidden rows must stay as they are: %#v", got)
	}
}
