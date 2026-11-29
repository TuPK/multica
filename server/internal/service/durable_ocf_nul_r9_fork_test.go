package service

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/util"
)

func TestOCFHistoryNULPreflight(t *testing.T) {
	for _, tc := range []struct {
		name, row string
		invalid   bool
	}{
		{"nested value", `{"details":{"a":[{"note":"\u0000"}]}}`, true},
		{"nested key", `{"details":{"a":{"bad\u0000key":1}}}`, true},
		{"escaped literal", `{"details":{"note":"\\u0000"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := preflightOCFHistoryStrings(map[string][]byte{"history/governance.ndjson": []byte(tc.row)}, []string{ocfPartGovernance})
			if (err != nil) != tc.invalid {
				t.Fatalf("error = %v, invalid = %v", err, tc.invalid)
			}
		})
	}
	if err := preflightOCFHistoryStrings(map[string][]byte{"structure.json": []byte(`{"governance":{"policy":{"key":"\u0000"}}}`)}, nil); err == nil {
		t.Fatal("NUL in structure JSON was accepted")
	}
}

func TestOCFNestedNULLeavesStructureUnchanged(t *testing.T) {
	src, _ := ocfSourceCompany(t)
	files := readOCFZip(t, exportOCF(t, src, ExportOptions{History: true}))
	files["history/governance.ndjson"] = bytes.Replace(files["history/governance.ndjson"], []byte(`"details":{}`), []byte(`"details":{"nested":[{"note":"\u0000"}]}`), 1)
	if !bytes.Contains(files["history/governance.ndjson"], []byte(`\u0000`)) {
		t.Fatal("missing test NUL")
	}
	data := writeOCFZip(t, files)
	dst, _ := companyWorkspace(t)
	runtimeID := dst.Runtime(t, "NUL validation runtime")
	for _, dry := range []bool{true, false} {
		_, err := ImportOCF(context.Background(), dst.q, dst.Pool, util.MustParseUUID(dst.WorkspaceID), bytes.NewReader(data), int64(len(data)), ImportOptions{DryRun: dry, ActorID: util.MustParseUUID(dst.UserID), RuntimeID: util.MustParseUUID(runtimeID)})
		if err == nil || !strings.Contains(err.Error(), "NUL") {
			t.Fatalf("dry=%v: error = %v", dry, err)
		}
	}
	if n := dst.Count(t, `SELECT count(*) FROM agent WHERE workspace_id = $1 AND name = 'OCF Lead'`, dst.WorkspaceID); n != 0 {
		t.Fatalf("structure was written: %d agents", n)
	}
	if n := dst.Count(t, `SELECT count(*) FROM squad WHERE workspace_id = $1 AND name = 'OCF Squad'`, dst.WorkspaceID); n != 0 {
		t.Fatalf("structure was written: %d squads", n)
	}
	if n := dst.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id = $1 AND kind LIKE 'ocf.%'`, dst.WorkspaceID); n != 0 {
		t.Fatalf("history was written: %d events", n)
	}
}
