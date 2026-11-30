package impl

import "strings"

// escapeLike makes s match itself in a LIKE / ILIKE pattern: its % and _
// (and the escape \) stop being wildcards.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
