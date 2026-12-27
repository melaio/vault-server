// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// US-P126.1.2 AC8: each share link endpoint has its document in docs/api, with
// its id, method and path.
func TestShareRoutesHaveDocs(t *testing.T) {
	n := 0
	for _, rt := range (&Server{}).Routes() {
		if !strings.HasPrefix(rt.ID, "API-VAULT-SHARE-") {
			continue
		}
		n++
		raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "api", rt.ID+".md"))
		if err != nil {
			t.Errorf("%s: %v", rt.ID, err)
			continue
		}
		method, path, _ := strings.Cut(rt.Pattern, " ")
		for _, line := range []string{"id: " + rt.ID, "method: " + method, "path: " + path} {
			if !strings.Contains(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n"+line+"\n") {
				t.Errorf("%s.md has no %q line", rt.ID, line)
			}
		}
	}
	if n != 4 {
		t.Fatalf("%d share routes, want 4", n)
	}
}
