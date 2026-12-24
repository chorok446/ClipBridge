package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func TestEveryMessageHasEnglish(t *testing.T) {
	core, _ := filepath.Glob("*.go")
	windows, _ := filepath.Glob("../cmd/windows/*.go")
	for _, name := range append(core, windows...) {
		if strings.HasSuffix(name, "_test.go") || name == "lang.go" {
			continue
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, _ := strconv.Unquote(lit.Value)
			if strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) >= 0 && english[s] == "" {
				t.Errorf("%s: no English for %q", set.Position(lit.Pos()), s)
			}
			return true
		})
	}
	for ko, en := range english {
		if strings.Count(ko, "%") != strings.Count(en, "%") {
			t.Errorf("format mismatch: %q", ko)
		}
	}
}

// Swift and Kotlin pair both languages in place: tr("한국어", "English").
func TestAppsPairEveryMessage(t *testing.T) {
	hangul := regexp.MustCompile(`"[^"\n]*[가-힣][^"\n]*"`)
	kotlin, _ := filepath.Glob("../android/src/kr/clipbridge/*.kt")
	swift, _ := filepath.Glob("../Sources/ClipBridge/*.swift")
	if len(kotlin) == 0 || len(swift) == 0 {
		t.Fatal("sources not found")
	}
	for _, name := range append(kotlin, swift...) {
		if strings.HasSuffix(name, "AutoPolicy.kt") { // Matches labels of other apps.
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if code := strings.TrimSpace(line); strings.HasPrefix(code, "//") || strings.HasPrefix(code, "*") {
				continue
			}
			if hangul.MatchString(line) && !strings.Contains(line, "tr(\"") {
				t.Errorf("%s:%d: not translated: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestReplyLanguage(t *testing.T) {
	h, addr := testHub(t)
	a := connect(t, h, addr)
	for lang, want := range map[string]string{"en": "Nothing was shared in the last 2 minutes", "": "최근 2분 이내에 공유한 항목이 없습니다"} {
		if _, _, err := exchange(addr, a.Pin, Request{Op: "get", Token: a.Token, Lang: lang}); err == nil || err.Error() != want {
			t.Fatalf("lang %q: %v", lang, err)
		}
	}
}
