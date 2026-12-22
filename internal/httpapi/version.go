package httpapi

import "runtime/debug"

// Version is the git commit this binary was built from, as Go recorded it at build time: the full 40-character
// id, with "+dirty" appended when the working tree had uncommitted changes. "unknown" when the build carried no
// version control information (go test, or a build outside a git checkout).
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "unknown"
	}
	if dirty {
		rev += "+dirty"
	}
	return rev
}
