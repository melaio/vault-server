// SPDX-License-Identifier: AGPL-3.0-only

package license

import (
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCoreIsFree(t *testing.T) {
	c := Current()
	if got := c.Edition(); got != "core" {
		t.Fatalf("Edition() = %q, want core", got)
	}
	for _, key := range []string{"", "  \n"} {
		st, err := c.Check(key, time.Now())
		if err != nil {
			t.Fatalf("Check(%q) error = %v, want nil", key, err)
		}
		if st != Free() {
			t.Fatalf("Check(%q) = %+v, want %+v", key, st, Free())
		}
	}
	if Free().Seats != 5 {
		t.Fatalf("Free().Seats = %d, want 5", Free().Seats)
	}
}

// US-SH2.1.1 AC3: a build without the EE module refuses every key and stays free.
func TestCoreRefusesKeys(t *testing.T) {
	st, err := Current().Check("MLV1.e30.c2ln", time.Now())
	if !errors.Is(err, ErrNoReader) {
		t.Fatalf("error = %v, want ErrNoReader", err)
	}
	if want := "this build can't read license keys: use the official image"; err.Error() != want {
		t.Fatalf("message = %q, want %q", err.Error(), want)
	}
	if st != Free() {
		t.Fatalf("status = %+v, want %+v", st, Free())
	}
}

type fakeEE struct{}

func (fakeEE) Edition() string { return "ee" }

func (fakeEE) Check(string, time.Time) (Status, error) {
	return Status{Plan: PlanTeam, Seats: 20}, nil
}

func TestRegister(t *testing.T) {
	Register(fakeEE{})
	t.Cleanup(func() { Register(nil) })
	if got := Current().Edition(); got != "ee" {
		t.Fatalf("Edition() after Register = %q, want ee", got)
	}
	Register(nil)
	if got := Current().Edition(); got != "core" {
		t.Fatalf("Edition() after Register(nil) = %q, want core", got)
	}
}

func TestFreeJSON(t *testing.T) {
	b, err := json.Marshal(Free())
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"plan":"free","seats":5,"grace":false}`; string(b) != want {
		t.Fatalf("json = %s, want %s", b, want)
	}
}

type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	n.t.Fatalf("license check used the network: %s", r.URL)
	return nil, errors.New("no network")
}

// US-SH2.1.1 AC4: checking a key never opens a connection.
func TestCheckIsOffline(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, key := range []string{"", "MLV1.e30.c2ln"} {
		_, _ = Current().Check(key, time.Now())
	}
}

// US-SH2.1.1 AC4: the package itself has no way to reach the network.
func TestNoNetworkImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "net" || strings.HasPrefix(path, "net/") {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}
