//go:build live

package server_test

// The live drift check runs only with -tags live (make live). It hits the
// real poe2db.tw and checks invariants, not exact text. A failure means the
// site's markup changed: run make fixtures and review the golden diff.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
	"github.com/Laratechs/poe2-db-mcp/internal/server"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

func liveService(t *testing.T) *server.Service {
	t.Helper()
	c := fetch.New(&fetch.Cache{Dir: t.TempDir()})
	return server.NewService(c, time.Hour)
}

func TestLiveSite(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	svc := liveService(t)

	ix, err := svc.Index(ctx)
	if err != nil {
		t.Fatalf("index discovery failed: %v", err)
	}
	if len(ix.Entries) < 5000 {
		t.Errorf("index has %d entries, want > 5000", len(ix.Entries))
	}
	if !strings.Contains(ix.Source, "cdn.poe2db.tw/json/autocompletecb_us.") {
		t.Errorf("index source %q is not the PoE2 file", ix.Source)
	}

	e, err := svc.Entity(ctx, "Exalted Orb")
	if err != nil {
		t.Fatal(err)
	}
	if e.Entry.Category != "Stackable Currency" || e.Page.Card == nil || e.Page.Card.Name != "Exalted Orb" {
		t.Errorf("Exalted Orb: category=%q card=%+v", e.Entry.Category, e.Page.Card)
	}

	comet, err := svc.Entity(ctx, "Comet")
	if err != nil {
		t.Fatal(err)
	}
	if comet.Page.Card == nil || len(comet.Page.Card.Blocks) == 0 {
		t.Fatal("Comet has no item card")
	}
	sec, _, err := svc.Section(ctx, "Comet", "Level Effect", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if sec.Total < 20 || len(sec.Section.Columns) < 3 {
		t.Errorf("Comet Level Effect: total=%d columns=%q", sec.Total, sec.Section.Columns)
	}
	sup, _, err := svc.Section(ctx, "Comet", "Supported By", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if sup.Total < 50 || !strings.Contains(sup.Section.Text[0], " · ") {
		t.Errorf("Comet Supported By: total=%d first=%q", sup.Total, sup.Section.Text)
	}
}

func TestLiveSiteTree(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	svc := liveService(t)

	l, err := svc.Tree(ctx)
	if err != nil {
		t.Fatalf("tree discovery or load failed: %v", err)
	}
	t.Logf("tree %s (previous %s) from %s", l.Source.Version, l.Source.Previous, l.Source.URL)
	o := l.Overview(nil)
	if n := o.Counts["keystones"]; n <= 30 {
		t.Errorf("tree has %d keystones, want > 30", n)
	}
	if n := o.Counts["main tree nodes"]; n <= 4000 {
		t.Errorf("tree has %d main-tree nodes, want > 4000", n)
	}
	r, err := svc.TreePath(ctx, server.TreePathInput{Class: "Witch", Targets: []string{"Chaos Inoculation"}})
	if err != nil {
		t.Fatal(err)
	}
	pr, ok := r.Data.(*tree.PathReport)
	if !ok || len(pr.Steps) != 1 || pr.Points < 10 || pr.Points > 30 {
		t.Errorf("Witch → Chaos Inoculation: want 10-30 points, got:\n%s", r.Markdown)
	}
}
