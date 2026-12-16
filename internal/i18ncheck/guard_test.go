package i18ncheck

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var requiredScopes = []string{"shared", "web", "apple", "android"}

type canonicalCatalog struct {
	Shared    map[string]string            `json:"shared"`
	Web       map[string]string            `json:"web"`
	Apple     map[string]string            `json:"apple"`
	Android   map[string]string            `json:"android"`
	Overrides map[string]map[string]string `json:"overrides"`
}

func (c canonicalCatalog) scopeMap(name string) map[string]string {
	switch name {
	case "shared":
		return c.Shared
	case "web":
		return c.Web
	case "apple":
		return c.Apple
	case "android":
		return c.Android
	default:
		return nil
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repo root containing go.mod")
		}
		dir = parent
	}
}

func hasCJK(s string) bool {
	for _, r := range s {
		switch {
		case r >= 0x4E00 && r <= 0x9FFF:
			return true
		case r >= 0x3400 && r <= 0x4DBF:
			return true
		case r >= 0x3000 && r <= 0x303F:
			return true
		case r >= 0xFF01 && r <= 0xFF5E:
			return true
		}
	}
	return false
}

func stripCommentsLineByLine(src string) []string {
	lines := strings.Split(src, "\n")
	out := make([]string, len(lines))
	inBlockComment := false
	inBacktick := false
	for idx, rawLine := range lines {
		if strings.Contains(rawLine, "i18n:allow-cjk") {
			out[idx] = ""
			continue
		}
		var b strings.Builder
		n := len(rawLine)
		inDouble := false
		inSingle := false
		for i := 0; i < n; i++ {
			c := rawLine[i]
			if inBlockComment {
				if c == '*' && i+1 < n && rawLine[i+1] == '/' {
					inBlockComment = false
					i++
				}
				continue
			}
			if inBacktick {
				b.WriteByte(c)
				if c == '`' {
					inBacktick = false
				}
				continue
			}
			if inDouble {
				b.WriteByte(c)
				if c == '\\' && i+1 < n {
					b.WriteByte(rawLine[i+1])
					i++
					continue
				}
				if c == '"' {
					inDouble = false
				}
				continue
			}
			if inSingle {
				b.WriteByte(c)
				if c == '\\' && i+1 < n {
					b.WriteByte(rawLine[i+1])
					i++
					continue
				}
				if c == '\'' {
					inSingle = false
				}
				continue
			}
			if c == '/' && i+1 < n {
				if rawLine[i+1] == '/' {
					break
				}
				if rawLine[i+1] == '*' {
					inBlockComment = true
					i++
					continue
				}
			}
			if c == '"' {
				b.WriteByte(c)
				inDouble = true
				continue
			}
			if c == '\'' {
				b.WriteByte(c)
				inSingle = true
				continue
			}
			if c == '`' {
				b.WriteByte(c)
				inBacktick = true
				continue
			}
			b.WriteByte(c)
		}
		out[idx] = b.String()
	}
	return out
}

func loadCatalog(t *testing.T, path string) canonicalCatalog {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var cat canonicalCatalog
	if err := json.Unmarshal(raw, &cat); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return cat
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestCanonicalI18nJSONValidAndSymmetric(t *testing.T) {
	root := repoRoot(t)
	en := loadCatalog(t, filepath.Join(root, "i18n", "en.json"))
	zh := loadCatalog(t, filepath.Join(root, "i18n", "zh-CN.json"))

	if en.Overrides == nil || zh.Overrides == nil {
		t.Fatal("i18n catalogs must include an 'overrides' section")
	}

	for _, scope := range requiredScopes {
		enMap := en.scopeMap(scope)
		zhMap := zh.scopeMap(scope)
		if len(enMap) == 0 {
			t.Errorf("i18n/en.json scope %q is empty", scope)
		}
		if len(zhMap) == 0 {
			t.Errorf("i18n/zh-CN.json scope %q is empty", scope)
		}

		for _, k := range sortedKeys(enMap) {
			v := enMap[k]
			if strings.TrimSpace(v) == "" {
				t.Errorf("i18n/en.json %s.%s is empty", scope, k)
			}
			if hasCJK(v) {
				t.Errorf("i18n/en.json %s.%s contains CJK characters: %q", scope, k, v)
			}
			if _, ok := zhMap[k]; !ok {
				t.Errorf("i18n/zh-CN.json missing key %s.%s present in en.json", scope, k)
			}
		}
		for _, k := range sortedKeys(zhMap) {
			v := zhMap[k]
			if strings.TrimSpace(v) == "" {
				t.Errorf("i18n/zh-CN.json %s.%s is empty", scope, k)
			}
			if _, ok := enMap[k]; !ok {
				t.Errorf("i18n/en.json missing key %s.%s present in zh-CN.json", scope, k)
			}
		}
	}
}

func TestSyncI18nScriptCheck(t *testing.T) {
	root := repoRoot(t)
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found in PATH")
	}
	cmd := exec.Command(py, filepath.Join(root, "scripts", "sync_i18n.py"), "--check")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sync_i18n.py --check failed: %v\n%s", err, string(out))
	}
}

func TestGoBackendNoHardcodedCJK(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{"cmd", "internal"}
	var violations []string

	for _, relDir := range dirs {
		absDir := filepath.Join(root, relDir)
		if _, err := os.Stat(absDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(absDir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			for idx, line := range stripCommentsLineByLine(string(raw)) {
				if hasCJK(line) {
					violations = append(violations, filepath.ToSlash(rel)+":"+strings.TrimSpace(line)+" (line "+itoa(idx+1)+")")
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", relDir, err)
		}
	}

	if len(violations) > 0 {
		t.Fatalf("hardcoded CJK found in Go backend (use canonical English + error code):\n%s", strings.Join(violations, "\n"))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
