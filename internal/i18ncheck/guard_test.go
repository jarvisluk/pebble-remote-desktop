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

var (
	requiredScopes = []string{"shared", "web", "apple", "android"}
	canonicalLocales = []string{
		"en", "zh-CN", "zh-TW", "ja", "ko", "ru", "es", "fr", "de",
	}
	appleLprojLocales = []string{
		"en", "zh-Hans", "zh-Hant", "ja", "ko", "ru", "es", "fr", "de",
	}
	appleResourceFiles = []string{
		"strings-en.json",
		"strings-zh.json",
		"strings-zh-TW.json",
		"strings-ja.json",
		"strings-ko.json",
		"strings-ru.json",
		"strings-es.json",
		"strings-fr.json",
		"strings-de.json",
	}
	androidKtFiles = []string{
		"StringsEn.kt",
		"StringsZh.kt",
		"StringsZhTW.kt",
		"StringsJa.kt",
		"StringsKo.kt",
		"StringsRu.kt",
		"StringsEs.kt",
		"StringsFr.kt",
		"StringsDe.kt",
	}
	androidValuesDirs = []string{
		"values",
		"values-zh-rCN",
		"values-b+zh+Hant",
		"values-ja",
		"values-ko",
		"values-ru",
		"values-es",
		"values-fr",
		"values-de",
	}
)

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
	if en.Overrides == nil {
		t.Fatal("i18n/en.json must include an 'overrides' section")
	}
	for _, scope := range requiredScopes {
		enMap := en.scopeMap(scope)
		if len(enMap) == 0 {
			t.Errorf("i18n/en.json scope %q is empty", scope)
		}
		for _, k := range sortedKeys(enMap) {
			v := enMap[k]
			if strings.TrimSpace(v) == "" {
				t.Errorf("i18n/en.json %s.%s is empty", scope, k)
			}
			if checkkit.HasCJK(v) {
				t.Errorf("i18n/en.json %s.%s contains CJK characters: %q", scope, k, v)
			}
		}
	}

	for _, loc := range canonicalLocales[1:] {
		cat := loadCatalog(t, filepath.Join(root, "i18n", loc+".json"))
		if cat.Overrides == nil {
			t.Fatalf("i18n/%s.json must include an 'overrides' section", loc)
		}
		for _, scope := range requiredScopes {
			enMap := en.scopeMap(scope)
			locMap := cat.scopeMap(scope)
			if len(locMap) == 0 {
				t.Errorf("i18n/%s.json scope %q is empty", loc, scope)
			}
			for _, k := range sortedKeys(enMap) {
				if _, ok := locMap[k]; !ok {
					t.Errorf("i18n/%s.json missing key %s.%s present in en.json", loc, scope, k)
				}
			}
			for _, k := range sortedKeys(locMap) {
				if strings.TrimSpace(locMap[k]) == "" {
					t.Errorf("i18n/%s.json %s.%s is empty", loc, scope, k)
				}
				if _, ok := enMap[k]; !ok {
					t.Errorf("i18n/en.json missing key %s.%s present in %s.json", scope, k, loc)
				}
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
	cmd := exec.Command(py, filepath.Join(root, "scripts", "sync_i18n.py"), "--check", "--require-targets")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sync_i18n.py --check --require-targets failed: %v\n%s", err, string(out))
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

func readGeneratedTSKeys(t *testing.T, path string) map[string]bool {
	t.Helper()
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

func TestWebReferencedI18nKeysExist(t *testing.T) {
	root := repoRoot(t)
	dictsByLocale := make(map[string]map[string]bool, len(canonicalLocales))
	for _, loc := range canonicalLocales {
		dictsByLocale[loc] = readGeneratedTSKeys(t, filepath.Join(root, "web", "src", "lib", "i18n", loc+".ts"))
	}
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
				for _, loc := range canonicalLocales {
					if !dictsByLocale[loc][key] {
						missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing web "+loc+" key "+key)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src: %v", err)
	}
	if len(missing) > 0 {
		t.Fatalf("referenced t(...) keys missing from web/src/lib/i18n/*.ts:\n%s", strings.Join(missing, "\n"))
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
		"web/src/lib/i18n/en.ts",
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
		"web/src/i18n/messages.ts": true,
		"web/src/i18n/index.ts":    true,
		"web/src/i18n/context.tsx": true,
	}
	var violations []string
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
			if strings.HasSuffix(d.Name(), "Tests.swift") || strings.HasSuffix(d.Name(), "Test.kt") || strings.HasSuffix(d.Name(), ".test.ts") || strings.HasSuffix(d.Name(), ".test.tsx") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			slashRel := filepath.ToSlash(rel)
			if skipFiles[slashRel] {
				return nil
			}
			if strings.HasPrefix(slashRel, "web/src/lib/i18n/") {
				return nil
			}
			if strings.Contains(slashRel, "/i18n/Strings") && strings.HasSuffix(d.Name(), ".kt") {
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
					violations = append(violations, slashRel+":"+itoa(idx+1)+" "+strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", spec.dir, err)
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
	byLproj := make(map[string]map[string]string, len(appleLprojLocales))
	for _, loc := range appleLprojLocales {
		p := filepath.Join(root, "apps/apple/PebbleRemoteDesktop", loc+".lproj", "InfoPlist.strings")
		byLproj[loc] = parseInfoPlistStrings(t, p)
	}
	en := byLproj["en"]
	for _, k := range sortedKeys(en) {
		if strings.TrimSpace(en[k]) == "" {
			t.Errorf("en.lproj/InfoPlist.strings key %q is empty", k)
		}
		if checkkit.HasCJK(en[k]) {
			t.Errorf("en.lproj/InfoPlist.strings key %q contains CJK: %q", k, en[k])
		}
	}
	for _, loc := range appleLprojLocales[1:] {
		m := byLproj[loc]
		for _, k := range sortedKeys(en) {
			v, ok := m[k]
			if !ok {
				t.Errorf("%s.lproj/InfoPlist.strings missing key %q", loc, k)
			} else if strings.TrimSpace(v) == "" {
				t.Errorf("%s.lproj/InfoPlist.strings key %q is empty", loc, k)
			}
		}
		for _, k := range sortedKeys(m) {
			if _, ok := en[k]; !ok {
				t.Errorf("en.lproj/InfoPlist.strings missing key %q present in %s.lproj", k, loc)
			}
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
			t.Errorf("%s must declare CFBundleLocalizations", rel)
		}
		for _, loc := range appleLprojLocales {
			if !strings.Contains(src, "<string>"+loc+"</string>") {
				t.Errorf("%s CFBundleLocalizations missing %q", rel, loc)
			}
		}
		for _, m := range plistUsageKeyRE.FindAllStringSubmatch(src, -1) {
			k := m[1]
			for _, loc := range appleLprojLocales {
				if _, ok := byLproj[loc][k]; !ok {
					t.Errorf("%s declares %s which is missing from %s.lproj/InfoPlist.strings", rel, k, loc)
				}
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
	appleDicts := make(map[string]map[string]string, len(appleResourceFiles))
	for _, res := range appleResourceFiles {
		appleDicts[res] = loadJSON(filepath.Join("apps/apple/PebbleRemoteDesktop/Resources", res))
	}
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
				for _, res := range appleResourceFiles {
					if _, ok := appleDicts[res][k]; !ok {
						missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing Apple "+res+" key "+k)
					}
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
	androidDicts := make(map[string]map[string]bool, len(androidKtFiles))
	for _, kt := range androidKtFiles {
		androidDicts[kt] = readKtKeys(filepath.Join("apps/android/app/src/main/java/com/jarvislu/pebbleremotedesktop/i18n", kt))
	}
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
				for _, kt := range androidKtFiles {
					if !androidDicts[kt][k] {
						missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing Android "+kt+" key "+k)
					}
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
	dictsByLocale := make(map[string]map[string]bool, len(canonicalLocales))
	for _, loc := range canonicalLocales {
		dictsByLocale[loc] = readGeneratedTSKeys(t, filepath.Join(root, "web", "src", "lib", "i18n", loc+".ts"))
	}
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
				for _, loc := range canonicalLocales {
					if !dictsByLocale[loc][key] {
						missing = append(missing, filepath.ToSlash(rel)+":"+itoa(idx+1)+" missing web "+loc+" key "+key)
					}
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
	for _, res := range appleResourceFiles {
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
	for _, loc := range appleLprojLocales {
		wantPath := loc + ".lproj/InfoPlist.strings"
		if !strings.Contains(src, wantPath) {
			t.Errorf("project.pbxproj missing InfoPlist.strings reference for %s", loc)
		}
	}
}

func TestAndroidLocalizedStringsXML(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range androidValuesDirs {
		p := filepath.Join(root, "apps", "android", "app", "src", "main", "res", dir, "strings.xml")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("missing Android localized strings.xml: %s (%v)", dir, err)
			continue
		}
		if !strings.Contains(string(raw), `name="app_name"`) {
			t.Errorf("Android %s/strings.xml missing app_name", dir)
		}
	}
}

func TestWailsTrayI18nParity(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "cmd", "pebble-remote-desktop-wails", "assets", "tray_i18n.json"))
	if err != nil {
		t.Fatalf("read tray_i18n.json: %v", err)
	}
	var tray map[string]map[string]string
	if err := json.Unmarshal(raw, &tray); err != nil {
		t.Fatalf("unmarshal tray_i18n.json: %v", err)
	}
	trayKeys := []string{
		"web_tray_open",
		"web_tray_data_dir",
		"web_tray_launch_at_login",
		"web_tray_start_hidden",
		"web_tray_quit",
	}
	for _, loc := range canonicalLocales {
		cat := loadCatalog(t, filepath.Join(root, "i18n", loc+".json"))
		entry, ok := tray[loc]
		if !ok {
			t.Errorf("tray_i18n.json missing locale %q", loc)
			continue
		}
		for _, k := range trayKeys {
			if entry[k] != cat.Web[k] {
				t.Errorf("tray_i18n.json[%s][%s] = %q, want %q from i18n/%s.json", loc, k, entry[k], cat.Web[k], loc)
			}
		}
	}
}

func TestCanonicalPlaceholderParity(t *testing.T) {
	root := repoRoot(t)
	en := loadCatalog(t, filepath.Join(root, "i18n", "en.json"))
	extractPlaceholders := func(s string) string {
		m := placeholderRE.FindAllString(s, -1)
		sort.Strings(m)
		return strings.Join(m, ",")
	}
	for _, loc := range canonicalLocales[1:] {
		cat := loadCatalog(t, filepath.Join(root, "i18n", loc+".json"))
		for _, scope := range requiredScopes {
			enMap := en.scopeMap(scope)
			locMap := cat.scopeMap(scope)
			for _, k := range sortedKeys(enMap) {
				lv, ok := locMap[k]
				if !ok {
					continue
				}
				eph := extractPlaceholders(enMap[k])
				lph := extractPlaceholders(lv)
				if eph != lph {
					t.Errorf("placeholder mismatch in %s %s.%s: en=[%s] %s=[%s]", loc, scope, k, eph, loc, lph)
				}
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
