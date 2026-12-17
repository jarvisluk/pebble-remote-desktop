package i18ncheck

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

var (
	tsBlockKeyValRE = regexp.MustCompile(`^\s*(?:'([^']+)'|"([^"]+)"|([A-Za-z0-9_.-]+))\s*:\s*('(?:\\'|[^'])*'|"(?:\\"|[^"])*")`)
	webTCallRE      = regexp.MustCompile(`\bt\(\s*(?:'([A-Za-z0-9_.-]+)'|"([A-Za-z0-9_.-]+)")`)
)

func parseWebMessagesTS(t *testing.T, path string) (map[string]string, map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	en := map[string]string{}
	zh := map[string]string{}
	cur := ""
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "const en:") || strings.HasPrefix(trim, "en:") || strings.HasPrefix(trim, "const en ="):
			if strings.Contains(trim, "{") {
				cur = "en"
				continue
			}
		case strings.HasPrefix(trim, "const zhCN:") || strings.HasPrefix(trim, "zhCN:") || strings.HasPrefix(trim, "'zh-CN':") || strings.HasPrefix(trim, `"zh-CN":`):
			if strings.Contains(trim, "{") {
				cur = "zh"
				continue
			}
		case trim == "};" || trim == "},":
			cur = ""
			continue
		}
		if cur == "" {
			continue
		}
		m := tsBlockKeyValRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key := m[1]
		if key == "" {
			key = m[2]
		}
		if key == "" {
			key = m[3]
		}
		val := m[4]
		if len(val) >= 2 {
			val = val[1 : len(val)-1]
		}
		if cur == "en" {
			en[key] = val
		} else {
			zh[key] = val
		}
	}
	return en, zh
}

func TestWebMessagesSymmetricAndEnglishClean(t *testing.T) {
	root := repoRoot(t)
	msgPath := filepath.Join(root, "web", "src", "i18n", "messages.ts")
	if _, err := os.Stat(msgPath); os.IsNotExist(err) {
		t.Skip("web/src/i18n/messages.ts not present")
	}
	en, zh := parseWebMessagesTS(t, msgPath)
	if len(en) == 0 || len(zh) == 0 {
		t.Fatalf("failed to parse web/src/i18n/messages.ts (en=%d, zh=%d)", len(en), len(zh))
	}
	for _, k := range sortedKeys(en) {
		v := en[k]
		if strings.TrimSpace(v) == "" {
			t.Errorf("web/src/i18n/messages.ts en.%s is empty", k)
		}
		if hasCJK(v) {
			t.Errorf("web/src/i18n/messages.ts en.%s contains CJK: %q", k, v)
		}
		if _, ok := zh[k]; !ok {
			t.Errorf("web/src/i18n/messages.ts zhCN missing key %q", k)
		}
	}
	for _, k := range sortedKeys(zh) {
		if strings.TrimSpace(zh[k]) == "" {
			t.Errorf("web/src/i18n/messages.ts zhCN.%s is empty", k)
		}
		if _, ok := en[k]; !ok {
			t.Errorf("web/src/i18n/messages.ts en missing key %q", k)
		}
	}
}

func TestWebReferencedI18nKeysExist(t *testing.T) {
	root := repoRoot(t)
	msgPath := filepath.Join(root, "web", "src", "i18n", "messages.ts")
	if _, err := os.Stat(msgPath); os.IsNotExist(err) {
		t.Skip("web/src/i18n/messages.ts not present")
	}
	en, zh := parseWebMessagesTS(t, msgPath)
	webSrc := filepath.Join(root, "web", "src")
	var missing []string
	err := filepath.WalkDir(webSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".ts" && ext != ".tsx" {
			return nil
		}
		if strings.HasSuffix(d.Name(), ".test.ts") || strings.HasSuffix(d.Name(), ".test.tsx") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for idx, line := range stripCommentsLineByLine(string(raw)) {
			for _, m := range webTCallRE.FindAllStringSubmatch(line, -1) {
				key := m[1]
				if key == "" {
					key = m[2]
				}
				if _, ok := en[key]; !ok {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing en key "+key)
				} else if _, ok := zh[key]; !ok {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing zhCN key "+key)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src: %v", err)
	}
	if len(missing) > 0 {
		t.Fatalf("referenced t(...) keys missing from web/src/i18n/messages.ts:\n%s", strings.Join(missing, "\n"))
	}
}

func TestEnglishResourcesNoCJK(t *testing.T) {
	root := repoRoot(t)
	candidates := []string{
		"apps/android/app/src/main/res/values/strings.xml",
		"apps/apple/PebbleRemoteDesktop/Resources/strings-en.json",
	}
	for _, rel := range candidates {
		abs := filepath.Join(root, rel)
		raw, err := os.ReadFile(abs)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("read %s: %v", rel, err)
		}
		for idx, line := range strings.Split(string(raw), "\n") {
			if hasCJK(line) {
				t.Errorf("English resource %s:%d contains CJK: %s", rel, idx+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestClientCodeNoHardcodedCJK(t *testing.T) {
	root := repoRoot(t)
	roots := []struct {
		dir  string
		exts map[string]bool
	}{
		{"apps/apple", map[string]bool{".swift": true}},
		{"apps/android/app/src/main/java", map[string]bool{".kt": true}},
		{"web/src", map[string]bool{".ts": true, ".tsx": true}},
	}
	skipFiles := map[string]bool{
		"web/src/i18n/messages.ts":  true,
		"web/src/lib/i18n/zh-CN.ts": true,
		"web/src/i18n/index.ts":     true,
		"web/src/i18n/context.tsx":  true,
	}
	// Pre-existing hardcoded CJK baselines in unowned client files; ratchet down to 0 as each file migrates to i18n SSOT.
	// TODO: migrate these remaining client strings to i18n/en.json + i18n/zh-CN.json and remove entries below.
	baselineMaxCJK := map[string]int{
		"apps/apple/PebbleRemoteDesktop/Core/RemoteClient.swift":                                  3,
		"apps/apple/PebbleRemoteDesktop/Views/DiagnosticsView.swift":                              1,
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/data/RemoteAppState.kt":  8,
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/data/RemoteModels.kt":    8,
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/ui/screens/HostsScreen.kt": 17,
		// Language picker native label ("简体中文") in SettingsView.tsx.
		"web/src/components/SettingsView.tsx": 1,
	}
	fileCounts := map[string]int{}
	fileSamples := map[string][]string{}
	for _, spec := range roots {
		absDir := filepath.Join(root, spec.dir)
		if _, err := os.Stat(absDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(absDir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "build" || d.Name() == ".build" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !spec.exts[strings.ToLower(filepath.Ext(d.Name()))] {
				return nil
			}
			if strings.HasSuffix(d.Name(), "Tests.swift") || strings.HasSuffix(d.Name(), "Test.kt") || strings.HasSuffix(d.Name(), ".test.ts") || strings.HasSuffix(d.Name(), ".test.tsx") || d.Name() == "StringsZh.kt" {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			slashRel := filepath.ToSlash(rel)
			if skipFiles[slashRel] {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for idx, line := range stripCommentsLineByLine(string(raw)) {
				if hasCJK(line) {
					fileCounts[slashRel]++
					fileSamples[slashRel] = append(fileSamples[slashRel], slashRel+":"+itoa(idx+1)+" "+strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", spec.dir, err)
		}
	}
	var violations []string
	for slashRel, count := range fileCounts {
		limit := baselineMaxCJK[slashRel]
		if count > limit {
			violations = append(violations, fileSamples[slashRel]...)
		}
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("hardcoded CJK found in client source (move to i18n catalog or add // i18n:allow-cjk for language pickers):\n%s", strings.Join(violations, "\n"))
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
