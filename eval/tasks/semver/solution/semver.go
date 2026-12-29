package semver

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Version struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease string
	Build      string
}

func isIdentChar(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '-'
}

func isDigits(s string) bool {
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

func parseCorePart(s string) (int, error) {
	if !isDigits(s) {
		return 0, fmt.Errorf("invalid numeric part %q", s)
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, fmt.Errorf("leading zero in %q", s)
	}
	return strconv.Atoi(s)
}

func validateIdents(s string, checkNumericLeadingZero bool) error {
	parts := strings.Split(s, ".")
	for _, p := range parts {
		if p == "" {
			return errors.New("empty identifier")
		}
		for i := 0; i < len(p); i++ {
			if !isIdentChar(p[i]) {
				return fmt.Errorf("invalid identifier char %q", p[i])
			}
		}
		if checkNumericLeadingZero && isDigits(p) && len(p) > 1 && p[0] == '0' {
			return fmt.Errorf("leading zero in numeric prerelease %q", p)
		}
	}
	return nil
}

func Parse(s string) (Version, error) {
	if s == "" {
		return Version{}, errors.New("empty version")
	}
	var build, pre string
	rest := s
	if idx := strings.IndexByte(rest, '+'); idx >= 0 {
		build = rest[idx+1:]
		if err := validateIdents(build, false); err != nil {
			return Version{}, fmt.Errorf("invalid build metadata: %w", err)
		}
		rest = rest[:idx]
	}
	if idx := strings.IndexByte(rest, '-'); idx >= 0 {
		pre = rest[idx+1:]
		if err := validateIdents(pre, true); err != nil {
			return Version{}, fmt.Errorf("invalid prerelease: %w", err)
		}
		rest = rest[:idx]
	}
	core := strings.Split(rest, ".")
	if len(core) != 3 {
		return Version{}, fmt.Errorf("expected MAJOR.MINOR.PATCH, got %q", rest)
	}
	major, err := parseCorePart(core[0])
	if err != nil {
		return Version{}, err
	}
	minor, err := parseCorePart(core[1])
	if err != nil {
		return Version{}, err
	}
	patch, err := parseCorePart(core[2])
	if err != nil {
		return Version{}, err
	}
	return Version{
		Major:      major,
		Minor:      minor,
		Patch:      patch,
		Prerelease: pre,
		Build:      build,
	}, nil
}

func Compare(a, b Version) int {
	if d := cmp.Compare(a.Major, b.Major); d != 0 {
		return d
	}
	if d := cmp.Compare(a.Minor, b.Minor); d != 0 {
		return d
	}
	if d := cmp.Compare(a.Patch, b.Patch); d != 0 {
		return d
	}
	if a.Prerelease == b.Prerelease {
		return 0
	}
	if a.Prerelease == "" {
		return 1
	}
	if b.Prerelease == "" {
		return -1
	}
	ap := strings.Split(a.Prerelease, ".")
	bp := strings.Split(b.Prerelease, ".")
	n := min(len(ap), len(bp))
	for i := 0; i < n; i++ {
		if ap[i] == bp[i] {
			continue
		}
		aNum, bNum := isDigits(ap[i]), isDigits(bp[i])
		switch {
		case aNum && bNum:
			if len(ap[i]) != len(bp[i]) {
				return cmp.Compare(len(ap[i]), len(bp[i]))
			}
			return cmp.Compare(ap[i], bp[i])
		case aNum && !bNum:
			return -1
		case !aNum && bNum:
			return 1
		default:
			return cmp.Compare(ap[i], bp[i])
		}
	}
	return cmp.Compare(len(ap), len(bp))
}

func CompareStrings(a, b string) (int, error) {
	va, err := Parse(a)
	if err != nil {
		return 0, err
	}
	vb, err := Parse(b)
	if err != nil {
		return 0, err
	}
	return Compare(va, vb), nil
}
