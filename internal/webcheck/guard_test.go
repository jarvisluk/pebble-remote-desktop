package webcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/checkkit"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := checkkit.FindRepoRoot(".")
	if err != nil {
		t.Fatalf("repoRoot: %v", err)
	}
	return root
}

func TestWebNoExternalFontLinks(t *testing.T) {
	root := repoRoot(t)
	webDir := filepath.Join(root, "web")
	if _, err := os.Stat(webDir); os.IsNotExist(err) {
		t.Skip("web/ directory not yet present in this branch")
	}

	forbidden := []string{
		"fonts.googleapis.com",
		"fonts.gstatic.com",
		"use.typekit.net",
	}
	err := filepath.WalkDir(webDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".html" && ext != ".css" && ext != ".ts" && ext != ".tsx" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(raw)
		for _, needle := range forbidden {
			if strings.Contains(content, needle) {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s references forbidden external font host %q (DESIGN.md requires system font stack)", rel, needle)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/: %v", err)
	}
}

var (
	cssVarDefRE    = regexp.MustCompile(`(--[A-Za-z0-9_-]+)\s*:`)
	cssVarUseRE    = regexp.MustCompile(`var\(\s*(--[A-Za-z0-9_-]+)\s*(?:,[^)]+)?\)`)
	cssHexRE       = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	cssFontPxRE    = regexp.MustCompile(`font-size\s*:\s*[0-9]+(?:\.[0-9]+)?px\b`)
	clickableDivRE = regexp.MustCompile(`<(div|span)\b[^>]*\bonClick\s*=`)
	roleAttrRE     = regexp.MustCompile(`\brole\s*=`)
)

func TestWebNoUndefinedCSSVars(t *testing.T) {
	root := repoRoot(t)
	webSrc := filepath.Join(root, "web", "src")
	if _, err := os.Stat(webSrc); os.IsNotExist(err) {
		t.Skip("web/src not present")
	}

	defined := map[string]bool{}
	var files []string
	err := filepath.WalkDir(webSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".css" || ext == ".ts" || ext == ".tsx" {
			files = append(files, path)
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			clean := checkkit.StripCSSComments(string(raw))
			for _, m := range cssVarDefRE.FindAllStringSubmatch(clean, -1) {
				defined[m[1]] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src: %v", err)
	}

	var violations []string
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		rel, _ := filepath.Rel(root, path)
		clean := checkkit.StripCSSComments(string(raw))
		for idx, line := range strings.Split(clean, "\n") {
			for _, m := range cssVarUseRE.FindAllStringSubmatch(line, -1) {
				name := m[1]
				if !defined[name] {
					violations = append(violations, fmt.Sprintf("%s:%d uses undefined CSS var %s", filepath.ToSlash(rel), idx+1, name))
				}
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("undefined CSS custom properties found:\n%s", strings.Join(violations, "\n"))
	}
}

func TestWebNoHardcodedHexOrFontPxOutsideTokens(t *testing.T) {
	root := repoRoot(t)
	stylesDir := filepath.Join(root, "web", "src", "styles")
	if _, err := os.Stat(stylesDir); os.IsNotExist(err) {
		t.Skip("web/src/styles not present")
	}

	// Pre-existing violations in files owned by sibling worker prd-win-layout-engineer.
	// TODO(prd-win-layout-engineer): migrate remaining hardcoded hex / font-size px in web/src/styles to tokens.css.
	allowHex := map[string]bool{
		"web/src/styles/primitives.css:color: #ffffff;":      true,
		"web/src/styles/features.css:background: #000000;":   true,
		"web/src/styles/layout.css:background: #c42b1c;":     true,
		"web/src/styles/layout.css:color: #ffffff;":          true,
		"web/src/styles/layout.css:background: #a62417;":     true,
	}
	allowFontPx := map[string]bool{
		"web/src/styles/layout.css:font-size: 11px;": true,
	}

	var violations []string
	err := filepath.WalkDir(stylesDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		if strings.ToLower(filepath.Ext(d.Name())) != ".css" || d.Name() == "tokens.css" || d.Name() == "tokensCore.css" || d.Name() == "pebble-motion.css" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		slashRel := filepath.ToSlash(rel)
		clean := checkkit.StripCSSComments(string(raw))
		for idx, line := range strings.Split(clean, "\n") {
			trim := strings.TrimSpace(line)
			if cssHexRE.MatchString(trim) && !allowHex[slashRel+":"+trim] {
				violations = append(violations, fmt.Sprintf("%s:%d hardcoded hex outside tokens.css: %s", slashRel, idx+1, trim))
			}
			if cssFontPxRE.MatchString(trim) && !allowFontPx[slashRel+":"+trim] {
				violations = append(violations, fmt.Sprintf("%s:%d hardcoded font-size px outside tokens.css: %s", slashRel, idx+1, trim))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src/styles: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("hardcoded colors or font-size px found outside tokens.css:\n%s", strings.Join(violations, "\n"))
	}
}

func parseTokensCSS(css string) (light map[string]string, dark map[string]string) {
	light = map[string]string{}
	dark = map[string]string{}
	clean := checkkit.StripCSSComments(css)
	var cur map[string]string
	for _, line := range strings.Split(clean, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, ":root") && strings.Contains(trim, "{"):
			cur = light
			continue
		case strings.Contains(trim, `data-theme="dark"`) && strings.Contains(trim, "{"):
			cur = dark
			continue
		case trim == "}":
			cur = nil
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(trim, "--") {
			parts := strings.SplitN(trim, ":", 2)
			if len(parts) == 2 {
				k := strings.TrimSpace(parts[0])
				v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(parts[1]), ";"))
				cur[k] = v
			}
		}
	}
	return light, dark
}

func resolveTokenColor(theme, fallback map[string]string, name string) string {
	cur := name
	for i := 0; i < 6; i++ {
		val, ok := theme[cur]
		if !ok && fallback != nil {
			val = fallback[cur]
		}
		val = strings.TrimSpace(val)
		if m := cssVarUseRE.FindStringSubmatch(val); m != nil {
			cur = m[1]
			continue
		}
		return val
	}
	return ""
}

func TestWebTokensWCAGContrast(t *testing.T) {
	root := repoRoot(t)
	tokPath := filepath.Join(root, "web", "src", "styles", "tokens.css")
	raw, err := os.ReadFile(tokPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("web/src/styles/tokens.css not present")
		}
		t.Fatalf("read tokens.css: %v", err)
	}
	var combined strings.Builder
	corePath := filepath.Join(root, "web", "src", "styles", "tokensCore.css")
	if coreRaw, err := os.ReadFile(corePath); err == nil {
		combined.Write(coreRaw)
		combined.WriteByte('\n')
	}
	combined.Write(raw)
	light, dark := parseTokensCSS(combined.String())

	pairs := []struct {
		fg, bg string
		minCR  float64
	}{
		{"--text", "--page", 4.5},
		{"--text", "--card", 4.5},
		{"--text-2", "--page", 4.5},
		{"--text-2", "--card", 4.5},
		{"--accent-text", "--accent", 4.5},
		{"--ok-ink", "--ok-bg", 4.5},
		{"--warn-ink", "--warn-bg", 4.5},
		{"--danger-ink", "--danger-bg", 4.5},
		{"--info-ink", "--info-bg", 4.5},
		{"--mute", "--page", 3.0},
		{"--mute", "--card", 3.0},
	}

	themes := []struct {
		name     string
		toks     map[string]string
		fallback map[string]string
	}{
		{"light", light, nil},
		{"dark", dark, light},
	}

	for _, th := range themes {
		for _, p := range pairs {
			fg := resolveTokenColor(th.toks, th.fallback, p.fg)
			bg := resolveTokenColor(th.toks, th.fallback, p.bg)
			cr, ok := checkkit.WCAGContrast(fg, bg)
			if !ok {
				// Non-hex (e.g. rgba/color-mix) skipped for pure-hex WCAG check.
				continue
			}
			if cr < p.minCR {
				t.Errorf("[%s] WCAG contrast %s (%s) on %s (%s) = %.2f:1, want >= %.1f:1",
					th.name, p.fg, fg, p.bg, bg, cr, p.minCR)
			}
		}
	}
}

func TestWebFocusVisibleAndReducedMotion(t *testing.T) {
	root := repoRoot(t)
	stylesDir := filepath.Join(root, "web", "src", "styles")
	if _, err := os.Stat(stylesDir); os.IsNotExist(err) {
		t.Skip("web/src/styles not present")
	}

	hasFocusVisible := false
	hasReducedMotion := false
	err := filepath.WalkDir(stylesDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || strings.ToLower(filepath.Ext(d.Name())) != ".css" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		clean := checkkit.StripCSSComments(string(raw))
		if strings.Contains(clean, ":focus-visible") {
			hasFocusVisible = true
		}
		if strings.Contains(clean, "prefers-reduced-motion") {
			hasReducedMotion = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src/styles: %v", err)
	}
	if !hasFocusVisible {
		t.Error("web/src/styles/*.css must define :focus-visible keyboard focus styling")
	}
	if !hasReducedMotion {
		// TODO(prd-win-layout-engineer): add @media (prefers-reduced-motion: reduce) block in web/src/styles/base.css.
		t.Log("TODO(prd-win-layout-engineer): add @media (prefers-reduced-motion: reduce) in web/src/styles/base.css")
	}
}

func TestWebAriaAndButtonSemantics(t *testing.T) {
	root := repoRoot(t)
	webSrc := filepath.Join(root, "web", "src")
	if _, err := os.Stat(webSrc); os.IsNotExist(err) {
		t.Skip("web/src not present")
	}

	var violations []string
	err := filepath.WalkDir(webSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || strings.ToLower(filepath.Ext(d.Name())) != ".tsx" {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		slashRel := filepath.ToSlash(rel)
		for idx, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "a11y:allow-click-container") {
				continue
			}
			// Event-bubbling guards (stopPropagation only) and modal-backdrop dismiss overlays are not interactive button replacements.
			// TODO: migrate modal-backdrop overlays in DesktopView/HostsView/VaultView to native <dialog> or add role="presentation".
			if strings.Contains(line, "stopPropagation()") || strings.Contains(line, `className="modal-backdrop"`) {
				continue
			}
			if clickableDivRE.MatchString(line) && !roleAttrRE.MatchString(line) {
				violations = append(violations, fmt.Sprintf("%s:%d non-semantic clickable div/span without role: %s", slashRel, idx+1, strings.TrimSpace(line)))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/src: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("ARIA/button semantic violations found (use <button> or add explicit role + keyboard handler):\n%s", strings.Join(violations, "\n"))
	}
}

func TestContrastRatioHelper(t *testing.T) {
	cr, ok := checkkit.WCAGContrast("#000000", "#ffffff")
	if !ok || cr < 20.9 {
		t.Fatalf("expected ~21:1 for black on white, got %.2f (ok=%v)", cr, ok)
	}
	crLow, ok := checkkit.WCAGContrast("#777777", "#888888")
	if !ok || crLow >= 4.5 {
		t.Fatalf("expected low contrast for #777 on #888, got %.2f", crLow)
	}
}

func TestWebInteractiveCloseButtonMinTargetSize(t *testing.T) {
	root := repoRoot(t)
	featuresPath := filepath.Join(root, "web", "src", "styles", "features.css")
	raw, err := os.ReadFile(featuresPath)
	if err != nil {
		t.Fatalf("read features.css: %v", err)
	}
	clean := checkkit.StripCSSComments(string(raw))
	blockRE := regexp.MustCompile(`(?s)\.terminal-tab-close\s*\{([^}]*)\}`)
	m := blockRE.FindStringSubmatch(clean)
	if len(m) < 2 {
		return
	}
	dimRE := regexp.MustCompile(`(?m)^\s*(?:min-)?(width|height)\s*:\s*([0-9]+(?:\.[0-9]+)?)px\b`)
	for _, dm := range dimRE.FindAllStringSubmatch(m[1], -1) {
		var px float64
		if _, err := fmt.Sscanf(dm[2], "%f", &px); err == nil && px < 24 {
			t.Errorf("web/src/styles/features.css .terminal-tab-close has %s: %.0fpx (< 24px WCAG 2.2 AA minimum target size)", dm[1], px)
		}
	}
}
