package personallink

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// The plan's limit holds only if every way a link becomes active asks roomForOne. This
// reads the store's own code, so a new way fails here until someone decides about it.
//
// reviewedActivations is every method that writes a link's status, with why it does or does
// not ask for room. A method that adds a link (calls insert) must ask.
var reviewedActivations = map[string]string{
	"Change":     "asks roomForOne when the link had run out (new times open it again)",
	"Replace":    "retires the old link, then asks roomForOne before inserting the new one",
	"Reopen":     "a cancelled booking gives the guest back the link they had: not a new link",
	"SetStatus":  "moves between the active statuses only",
	"Release":    "a booking attempt that failed gives back a link that was counted while claimed",
	"Claim":      "takes an active link for a booking attempt: claimed links count too",
	"MarkBooked": "retires: a used link does not count",
	"Cancel":     "retires",
	"load":       "retires: marks a link that ran out as expired",
}

func TestLimit_everyWayALinkBecomesActiveIsReviewed(t *testing.T) {
	src, err := os.ReadFile("personallink.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "personallink.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv == nil {
			continue
		}
		body := string(src[fset.Position(fn.Body.Pos()).Offset:fset.Position(fn.Body.End()).Offset])
		name := fn.Name.Name
		if name == "insert" || name == "roomForOne" {
			continue
		}
		if strings.Contains(body, "s.insert(") && !strings.Contains(body, "s.roomForOne(") {
			t.Errorf("%s adds a link without asking roomForOne: the plan's limit would not hold", name)
		}
		// Any method that writes a link's status: each is listed, so a new one is decided.
		writesStatus := strings.Contains(body, "UPDATE personal_links") &&
			(strings.Contains(body, "SET status") || strings.Contains(body, " status = ?") || strings.Contains(body, "status = CASE") || strings.Contains(body, "status = claimed_from"))
		if !writesStatus {
			continue
		}
		seen[name] = true
		if _, ok := reviewedActivations[name]; !ok {
			t.Errorf("%s writes personal_links with an active status and is not in reviewedActivations: "+
				"decide whether it can make a link active again, and so whether it must ask roomForOne", name)
		}
		if name == "Change" && !strings.Contains(body, "s.roomForOne(") {
			t.Errorf("Change no longer asks roomForOne")
		}
	}
	for name := range reviewedActivations {
		if !seen[name] {
			t.Errorf("reviewedActivations lists %s, which no longer writes an active status: remove it", name)
		}
	}
}
