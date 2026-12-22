package update

import (
	"strconv"
	"strings"
)

// Version represents a parsed Semantic Version (major.minor.patch[-prerelease]).
type Version struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease []string
	Normalized string
}

func parseNonNegInt(raw string) (int, bool) {
	if raw == "" || (len(raw) > 1 && raw[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func isValidPrereleaseID(ident string) bool {
	if ident == "" {
		return false
	}
	allDigits := true
	for i := 0; i < len(ident); i++ {
		ch := ident[i]
		if ch >= '0' && ch <= '9' {
			continue
		}
		allDigits = false
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '-' {
			continue
		}
		return false
	}
	if allDigits && len(ident) > 1 && ident[0] == '0' {
		return false
	}
	return true
}

// ParseVersion parses a semantic version string with optional leading 'v'/'V' and build metadata.
func ParseVersion(raw string) (Version, bool) {
	text := strings.TrimSpace(raw)
	if strings.HasPrefix(text, "v") || strings.HasPrefix(text, "V") {
		text = text[1:]
	}
	if text == "" {
		return Version{}, false
	}
	if idx := strings.IndexByte(text, '+'); idx >= 0 {
		text = text[:idx]
	}
	core := text
	preStr := ""
	if idx := strings.IndexByte(text, '-'); idx >= 0 {
		core = text[:idx]
		preStr = text[idx+1:]
		if preStr == "" {
			return Version{}, false
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	maj, ok1 := parseNonNegInt(parts[0])
	minV, ok2 := parseNonNegInt(parts[1])
	pat, ok3 := parseNonNegInt(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return Version{}, false
	}
	var pre []string
	if preStr != "" {
		ids := strings.Split(preStr, ".")
		for _, id := range ids {
			if !isValidPrereleaseID(id) {
				return Version{}, false
			}
		}
		pre = ids
	}
	norm := strconv.Itoa(maj) + "." + strconv.Itoa(minV) + "." + strconv.Itoa(pat)
	if preStr != "" {
		norm += "-" + preStr
	}
	return Version{
		Major:      maj,
		Minor:      minV,
		Patch:      pat,
		Prerelease: pre,
		Normalized: norm,
	}, true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Compare compares two parsed semantic versions (-1 if a < b, 0 if equal, +1 if a > b).
func Compare(a, b Version) int {
	if a.Major != b.Major {
		if a.Major < b.Major {
			return -1
		}
		return 1
	}
	if a.Minor != b.Minor {
		if a.Minor < b.Minor {
			return -1
		}
		return 1
	}
	if a.Patch != b.Patch {
		if a.Patch < b.Patch {
			return -1
		}
		return 1
	}
	aPre, bPre := len(a.Prerelease) > 0, len(b.Prerelease) > 0
	if !aPre && !bPre {
		return 0
	}
	if !aPre && bPre {
		return 1
	}
	if aPre && !bPre {
		return -1
	}
	n := len(a.Prerelease)
	if len(b.Prerelease) < n {
		n = len(b.Prerelease)
	}
	for i := 0; i < n; i++ {
		ai, bi := a.Prerelease[i], b.Prerelease[i]
		if ai == bi {
			continue
		}
		aNum, bNum := isAllDigits(ai), isAllDigits(bi)
		if aNum && bNum {
			av, _ := strconv.Atoi(ai)
			bv, _ := strconv.Atoi(bi)
			if av < bv {
				return -1
			}
			return 1
		}
		if aNum && !bNum {
			return -1
		}
		if !aNum && bNum {
			return 1
		}
		if ai < bi {
			return -1
		}
		return 1
	}
	if len(a.Prerelease) < len(b.Prerelease) {
		return -1
	}
	if len(a.Prerelease) > len(b.Prerelease) {
		return 1
	}
	return 0
}

// IsNewer returns true if candidate is strictly newer than current by SemVer.
func IsNewer(candidate, current string) bool {
	cv, ok1 := ParseVersion(candidate)
	curV, ok2 := ParseVersion(current)
	if !ok1 || !ok2 {
		return false
	}
	return Compare(cv, curV) > 0
}
