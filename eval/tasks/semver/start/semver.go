package semver

import "errors"

type Version struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease string
	Build      string
}

func Parse(s string) (Version, error) {
	return Version{}, errors.New("not implemented")
}

func Compare(a, b Version) int {
	return 0
}

func CompareStrings(a, b string) (int, error) {
	return 0, errors.New("not implemented")
}
