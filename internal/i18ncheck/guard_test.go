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

	"github.com/jarvisluk/pebble-kit/checkkit"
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
	root, err := checkkit.FindRepoRoot(".")
	if err != nil {
		t.Fatalf("repoRoot: %v", err)
	}
	return root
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
			if checkkit.HasCJK(v) {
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
	entries, err := os.ReadDir(filepath.Join(root, "i18n"))
	if err != nil {
		t.Fatalf("read i18n dir: %v", err)
	}
	var locales []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		locales = append(locales, strings.TrimSuffix(entry.Name(), ".json"))
	}
	sort.Strings(locales)
	args := []string{filepath.Join(root, "scripts", "sync_i18n.py"), "--check"}
	if len(locales) > 0 {
		args = append(args, "--locales", strings.Join(locales, ","))
	}
	cmd := exec.Command(py, args...)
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
			src := string(raw)
			rawLines := strings.Split(src, "\n")
			for idx, line := range strings.Split(checkkit.StripCommentsLineByLine(src), "\n") {
				if strings.Contains(rawLines[idx], "i18n:allow-cjk") {
					continue
				}
				if checkkit.HasCJK(line) {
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
		if checkkit.HasCJK(v) {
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
		for idx, line := range strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n") {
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
		"apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/i18n/StringsEn.kt",
		"apps/apple/PebbleRemoteDesktop/Resources/strings-en.json",
		"apps/apple/PebbleRemoteDesktop/en.lproj/InfoPlist.strings",
		"apps/apple/PebbleRemoteDesktop/Info-iOS.plist",
		"apps/apple/PebbleRemoteDesktop/Info-macOS.plist",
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
			if checkkit.HasCJK(line) {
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
	// Only the native language picker self-label ("简体中文") is grandfathered.
	baselineMaxCJK := map[string]int{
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
			src := string(raw)
			rawLines := strings.Split(src, "\n")
			for idx, line := range strings.Split(checkkit.StripCommentsLineByLine(src), "\n") {
				if strings.Contains(rawLines[idx], "i18n:allow-cjk") {
					continue
				}
				if checkkit.HasCJK(line) {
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

var (
	infoPlistEntryRE = regexp.MustCompile(`(?m)^\s*"([^"]+)"\s*=\s*"((?:\\.|[^"])*)"\s*;`)
	plistUsageKeyRE  = regexp.MustCompile(`<key>([A-Za-z0-9_]+UsageDescription)</key>`)
	placeholderRE    = regexp.MustCompile(`\{\{?[A-Za-z0-9_]+\}?\}|%[0-9]*\$?[@dfs]`)
	appleDiagCallRE  = regexp.MustCompile(`(?:diagLocalized|PebbleI18n\.t)\(\s*"([^"]+)"`)
	webGuestCallRE   = regexp.MustCompile(`\b(?:gt|guestText)\(\s*(?:'([A-Za-z0-9_.-]+)'|"([A-Za-z0-9_.-]+)")`)
	androidI18nRE    = regexp.MustCompile(`PebbleI18n\.t\(\s*"([^"]+)"`)
	ktMapKeyRE       = regexp.MustCompile(`"([^"]+)"\s+to\s+"`)
)

func parseInfoPlistStrings(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	out := map[string]string{}
	for _, m := range infoPlistEntryRE.FindAllStringSubmatch(string(raw), -1) {
		out[m[1]] = m[2]
	}
	return out
}

func TestInfoPlistStringsLocalizationParity(t *testing.T) {
	root := repoRoot(t)
	en := parseInfoPlistStrings(t, filepath.Join(root, "apps/apple/PebbleRemoteDesktop/en.lproj/InfoPlist.strings"))
	zh := parseInfoPlistStrings(t, filepath.Join(root, "apps/apple/PebbleRemoteDesktop/zh-Hans.lproj/InfoPlist.strings"))
	for _, k := range sortedKeys(en) {
		if _, ok := zh[k]; !ok {
			t.Errorf("zh-Hans.lproj/InfoPlist.strings missing key %q", k)
		}
		if checkkit.HasCJK(en[k]) {
			t.Errorf("en.lproj/InfoPlist.strings key %q contains CJK: %q", k, en[k])
		}
	}
	for _, k := range sortedKeys(zh) {
		if _, ok := en[k]; !ok {
			t.Errorf("en.lproj/InfoPlist.strings missing key %q", k)
		}
	}
	for _, rel := range []string{
		"apps/apple/PebbleRemoteDesktop/Info-iOS.plist",
		"apps/apple/PebbleRemoteDesktop/Info-macOS.plist",
	} {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		src := string(raw)
		if !strings.Contains(src, "<key>CFBundleLocalizations</key>") {
			t.Errorf("%s must declare CFBundleLocalizations (en, zh-Hans)", rel)
		}
		for _, m := range plistUsageKeyRE.FindAllStringSubmatch(src, -1) {
			k := m[1]
			if _, ok := en[k]; !ok {
				t.Errorf("%s declares %s which is missing from en.lproj/InfoPlist.strings", rel, k)
			}
			if _, ok := zh[k]; !ok {
				t.Errorf("%s declares %s which is missing from zh-Hans.lproj/InfoPlist.strings", rel, k)
			}
		}
	}
}

func TestClientReferencedI18nKeysExist(t *testing.T) {
	root := repoRoot(t)
	loadJSON := func(rel string) map[string]string {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal %s: %v", rel, err)
		}
		return m
	}
	enApple := loadJSON("apps/apple/PebbleRemoteDesktop/Resources/strings-en.json")
	zhApple := loadJSON("apps/apple/PebbleRemoteDesktop/Resources/strings-zh.json")
	var missing []string
	if err := filepath.WalkDir(filepath.Join(root, "apps/apple"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".swift") || strings.HasSuffix(d.Name(), "Tests.swift") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for idx, line := range strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n") {
			for _, m := range appleDiagCallRE.FindAllStringSubmatch(line, -1) {
				k := m[1]
				if strings.Contains(k, `\(`) {
					continue
				}
				if _, ok := enApple[k]; !ok {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing Apple en key "+k)
				} else if _, ok := zhApple[k]; !ok {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing Apple zh key "+k)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("walk apps/apple: %v", err)
	}

	readKtKeys := func(rel string) map[string]bool {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		out := map[string]bool{}
		for _, m := range ktMapKeyRE.FindAllStringSubmatch(string(raw), -1) {
			out[m[1]] = true
		}
		return out
	}
	enKt := readKtKeys("apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/i18n/StringsEn.kt")
	zhKt := readKtKeys("apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/i18n/StringsZh.kt")
	if err := filepath.WalkDir(filepath.Join(root, "apps/android/app/src/main/java"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".kt") || strings.Contains(filepath.ToSlash(path), "/i18n/") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for idx, line := range strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n") {
			for _, m := range androidI18nRE.FindAllStringSubmatch(line, -1) {
				k := m[1]
				if !enKt[k] {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing Android en key "+k)
				} else if !zhKt[k] {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing Android zh key "+k)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("walk apps/android: %v", err)
	}
	if len(missing) > 0 {
		t.Fatalf("missing client i18n references:\n%s", strings.Join(missing, "\n"))
	}
}

func TestWebGuestReferencedI18nKeysExist(t *testing.T) {
	root := repoRoot(t)
	enPath := filepath.Join(root, "web", "src", "lib", "i18n", "en.ts")
	zhPath := filepath.Join(root, "web", "src", "lib", "i18n", "zh-CN.ts")
	if _, err := os.Stat(enPath); os.IsNotExist(err) {
		t.Skip("web/src/lib/i18n/en.ts not present")
	}
	readTSKeys := func(path string) map[string]bool {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		out := map[string]bool{}
		for _, line := range strings.Split(string(raw), "\n") {
			if m := tsBlockKeyValRE.FindStringSubmatch(line); m != nil {
				k := m[1]
				if k == "" {
					k = m[2]
				}
				if k == "" {
					k = m[3]
				}
				if k != "" {
					out[k] = true
				}
			}
		}
		return out
	}
	enKeys := readTSKeys(enPath)
	zhKeys := readTSKeys(zhPath)
	var missing []string
	err := filepath.WalkDir(filepath.Join(root, "web", "src"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if (ext != ".ts" && ext != ".tsx") || strings.HasSuffix(d.Name(), ".test.ts") || strings.HasSuffix(d.Name(), ".test.tsx") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for idx, line := range strings.Split(checkkit.StripCommentsLineByLine(string(raw)), "\n") {
			for _, m := range webGuestCallRE.FindAllStringSubmatch(line, -1) {
				key := m[1]
				if key == "" {
					key = m[2]
				}
				if !enKeys[key] {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing web en key "+key)
				} else if !zhKeys[key] {
					missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing web zh-CN key "+key)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src: %v", err)
	}
	if len(missing) > 0 {
		t.Fatalf("missing web gt()/guestText() i18n references:\n%s", strings.Join(missing, "\n"))
	}
}

func TestAppleXcodeBundlesI18nResources(t *testing.T) {
	root := repoRoot(t)
	pbxPath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop.xcodeproj", "project.pbxproj")
	raw, err := os.ReadFile(pbxPath)
	if err != nil {
		t.Fatalf("read project.pbxproj: %v", err)
	}
	src := string(raw)
	for _, res := range []string{"strings-en.json", "strings-zh.json"} {
		filePath := filepath.Join(root, "apps", "apple", "PebbleRemoteDesktop", "Resources", res)
		if _, err := os.Stat(filePath); err != nil {
			t.Fatalf("missing Apple i18n resource %s: %v", res, err)
		}
		if !strings.Contains(src, "path = \"Resources/"+res+"\"") && !strings.Contains(src, "path = Resources/"+res) {
			t.Errorf("project.pbxproj missing PBXFileReference for Resources/%s", res)
		}
		if got := strings.Count(src, "/* "+res+" in Resources */,"); got < 2 {
			t.Errorf("project.pbxproj expected %s in Resources build phase for both iOS and macOS targets (>=2 refs), got %d", res, got)
		}
	}
}

func TestCanonicalPlaceholderParity(t *testing.T) {
	root := repoRoot(t)
	en := loadCatalog(t, filepath.Join(root, "i18n", "en.json"))
	zh := loadCatalog(t, filepath.Join(root, "i18n", "zh-CN.json"))
	extractPlaceholders := func(s string) string {
		m := placeholderRE.FindAllString(s, -1)
		sort.Strings(m)
		return strings.Join(m, ",")
	}
	for _, scope := range requiredScopes {
		enMap := en.scopeMap(scope)
		zhMap := zh.scopeMap(scope)
		for _, k := range sortedKeys(enMap) {
			zv, ok := zhMap[k]
			if !ok {
				continue
			}
			eph := extractPlaceholders(enMap[k])
			zph := extractPlaceholders(zv)
			if eph != zph {
				t.Errorf("placeholder mismatch in %s.%s: en=[%s] zh=[%s]", scope, k, eph, zph)
			}
		}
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
