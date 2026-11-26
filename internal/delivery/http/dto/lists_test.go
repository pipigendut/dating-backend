package base

import (
	"encoding/json"
	"testing"
	"time"
)

type item struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

type page struct {
	Items  []item          `json:"items"`
	Nested *page           `json:"nested,omitempty"`
	Raw    json.RawMessage `json:"raw"`
	Bytes  []byte          `json:"bytes"`
	When   time.Time       `json:"when"`
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(withEmptyLists(v))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestListsAreNeverNull(t *testing.T) {
	var none []item
	if got := encode(t, none); got != "[]" {
		t.Fatalf("a nil top-level list = %s, want []", got)
	}

	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got := encode(t, page{
		Items:  []item{{Name: "a"}},
		Nested: &page{When: when},
		Raw:    json.RawMessage(`{"x":1}`),
		When:   when,
	})
	want := `{"items":[{"name":"a","tags":[]}],"nested":{"items":[],"raw":null,"bytes":null,"when":"2026-01-01T00:00:00Z"},"raw":{"x":1},"bytes":null,"when":"2026-01-01T00:00:00Z"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// A pointer to a struct and a struct inside an interface field.
	if got := encode(t, &page{}); got != `{"items":[],"raw":null,"bytes":null,"when":"0001-01-01T00:00:00Z"}` {
		t.Fatalf("pointer: %s", got)
	}
	// gin.H responses are maps.
	if got := encode(t, map[string]any{"page": page{}, "list": []int(nil)}); got != `{"list":[],"page":{"items":[],"raw":null,"bytes":null,"when":"0001-01-01T00:00:00Z"}}` {
		t.Fatalf("map: %s", got)
	}
	if got := encode(t, nil); got != "null" {
		t.Fatalf("nil data: %s", got)
	}
}
