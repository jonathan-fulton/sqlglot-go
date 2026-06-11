package generator

import (
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func TestSmoke(t *testing.T) {
	g, err := New("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := g.Generate(exp.New(exp.Null), true)
	if err != nil {
		t.Fatal(err)
	}
	if sql != "NULL" {
		t.Fatalf("got %q, want NULL", sql)
	}
	t.Logf("registered handlers: %d", len(baseHandlers))
}
