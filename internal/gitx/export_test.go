package gitx

// Exports for the external test package.

func ParseVersion(s string) (major, minor int, version string, ok bool) { return parseVersion(s) }
