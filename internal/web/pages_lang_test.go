// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPageLang(t *testing.T) {
	for header, want := range map[string]string{
		"":                                  "en",
		"vi":                                "vi",
		"vi-VN,vi;q=0.9,en-US;q=0.8":        "vi",
		"en-US,en;q=0.9,vi;q=0.8":           "en",
		"en;q=0.5, vi;q=0.7":                "vi",
		"fr-FR,fr;q=0.9,vi;q=0.5":           "vi",
		"fr-FR,de;q=0.9":                    "en",
		"vi;q=0":                            "en",
		"vietnamese":                        "en",
	} {
		r := httptest.NewRequest("GET", "/auth/sign-in", nil)
		if header != "" {
			r.Header.Set("Accept-Language", header)
		}
		if got := pageLang(r); got != want {
			t.Errorf("pageLang(%q) = %q, want %q", header, got, want)
		}
	}
}

// A browser that prefers Vietnamese gets the pages, and a form's error, in
// Vietnamese; everyone else, and every JSON answer, keeps English.
func TestPagesInVietnamese(t *testing.T) {
	a := newAuthServer(t, nil)
	vi := map[string]string{"Accept-Language": "vi-VN,vi;q=0.9,en;q=0.8"}
	check := func(path string, wants ...string) {
		t.Helper()
		res, body := a.call(t, "GET", path, nil, vi)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s = %d %s", path, res.StatusCode, body)
		}
		for _, want := range append(wants, `<html lang="vi">`) {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s has no %q:\n%s", path, want, body)
			}
		}
	}
	check("/setup", "<h1>Thiết lập server này</h1>", "Tạo admin</button>")
	a.setupAdmin(t)
	check("/auth/sign-in", "<h1>Đăng nhập</h1>", "Quên mật khẩu?", "Đăng nhập để mở vault")
	check("/auth/forgot", "<h1>Đặt lại mật khẩu</h1>", "Về trang đăng nhập")

	if _, body := a.call(t, "GET", "/auth/sign-in", nil, nil); !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, "<h1>Sign in</h1>") {
		t.Errorf("sign-in without Accept-Language isn't in English:\n%s", body)
	}

	res, body := a.call(t, "POST", "/auth/sign-in", url.Values{"email": {"nobody@example.com"}, "password": {"a wrong password 1"}}, vi)
	if res.StatusCode != 401 || !strings.Contains(body, "Email hoặc mật khẩu không đúng") {
		t.Errorf("a refused form = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "nobody@example.com", "password": "a wrong password 1"}, vi)
	if res.StatusCode != 401 || !strings.Contains(body, "that email or password isn't right") {
		t.Errorf("a refused JSON request = %d %s", res.StatusCode, body)
	}
}

// The address in a translated sentence is escaped.
func TestTranslationEscapes(t *testing.T) {
	for _, lang := range pageLangs {
		if got := string(trHTML(lang, "You're invited as <strong>%s</strong>.", `<script>"x"`)); strings.Contains(got, "<script>") || !strings.Contains(got, "<strong>&lt;script&gt;") {
			t.Errorf("%s: %s", lang, got)
		}
	}
}

// Every word of the templates, every title and every lead has a translation
// with the same number of %s.
func TestEveryPageTextIsTranslated(t *testing.T) {
	src, err := os.ReadFile("pages.go")
	must(t, err)
	var keys []string
	// Without the Go comments: one of them shows how a template writes its words.
	templates := regexp.MustCompile(`(?m)^//.*$`).ReplaceAllString(string(src), "")
	for _, m := range regexp.MustCompile(`\{\{t "([^"]+)"`).FindAllStringSubmatch(templates, -1) {
		keys = append(keys, m[1])
	}
	if len(keys) < 50 {
		t.Fatalf("only %d texts found in pages.go", len(keys))
	}
	for _, p := range pages {
		keys = append(keys, p.title)
		if p.lead != "" {
			keys = append(keys, p.lead)
		}
	}
	for _, k := range keys {
		v, ok := viText[k]
		if !ok {
			t.Errorf("no Vietnamese for %q", k)
		} else if strings.Count(k, "%s") != strings.Count(v, "%s") {
			t.Errorf("%q and %q take different arguments", k, v)
		}
	}
}
