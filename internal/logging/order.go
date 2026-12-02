package logging

import "log/slog"

// How a line's fields are laid out, in both formats: the uuid right after
// the level, the component before the message, who made it at the end.
const (
	keyUUID      = "uuid"
	keyComponent = "component"
)

var trailing = []string{"user_id", "admin_id"}

// fields is a line's attributes sorted into the layout.
type fields struct {
	uuid, component string
	rest            []slog.Attr
	last            []slog.Attr // in trailing's order
}

func sortFields(attrs []slog.Attr) fields {
	var f fields
	tail := map[string]slog.Attr{}
	for _, a := range attrs {
		switch {
		case a.Key == keyUUID:
			f.uuid = a.Value.String()
		case a.Key == keyComponent:
			f.component = a.Value.String()
		case contains(trailing, a.Key):
			tail[a.Key] = a
		default:
			f.rest = append(f.rest, a)
		}
	}
	for _, k := range trailing {
		if a, ok := tail[k]; ok {
			f.last = append(f.last, a)
		}
	}
	return f
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
