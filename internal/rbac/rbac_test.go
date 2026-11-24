package rbac

import "testing"

func TestSetHas(t *testing.T) {
	moderator := NewSet(false, []Permission{UsersView, VerificationsReview})
	if !moderator.Has(UsersView) || !moderator.Has(VerificationsReview) {
		t.Fatal("granted permissions missing")
	}
	if moderator.Has(AdminsManage) {
		t.Fatal("a permission that was not granted is held")
	}

	super := NewSet(true, nil)
	for _, d := range Catalog {
		if !super.Has(d.Key) {
			t.Fatalf("super role lacks %s", d.Key)
		}
	}
	// Permissions added in the future are covered without listing them.
	if !super.Has(Permission("future.permission")) {
		t.Fatal("super role does not cover permissions it does not list")
	}
	if len(super.List()) != len(Catalog) {
		t.Fatalf("super List() = %d permissions, want the whole catalog (%d)", len(super.List()), len(Catalog))
	}
}

func TestCatalogKeysAreUniqueAndKnown(t *testing.T) {
	seen := map[Permission]bool{}
	for _, d := range Catalog {
		if seen[d.Key] {
			t.Fatalf("duplicate permission %s", d.Key)
		}
		seen[d.Key] = true
		if !IsKnown(d.Key) {
			t.Fatalf("%s is in the catalog but not known", d.Key)
		}
	}
	if IsKnown("made.up") {
		t.Fatal("an unknown permission is reported as known")
	}
}
