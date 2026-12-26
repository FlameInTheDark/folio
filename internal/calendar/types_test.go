package calendar

import "testing"

func TestNormalizeColor(t *testing.T) {
	valid := map[string]string{
		"#AABBCC":     "#aabbcc",
		"  #abcdef  ": "#abcdef",
		"#112233FF":   "#112233",
		"#11223344":   "#112233",
		"#000000":     "#000000",
		"#aabbcczz":   "#aabbcc",
	}
	for input, want := range valid {
		if got := NormalizeColor(input); got != want {
			t.Errorf("NormalizeColor(%q) = %q, want %q", input, got, want)
		}
	}
	for _, input := range []string{"", "#", "#abc", "#12345g", "#1234567", "123456", "blue"} {
		if got := NormalizeColor(input); got != "" {
			t.Errorf("NormalizeColor(%q) = %q, want empty", input, got)
		}
	}
}

func TestDefaultPalette(t *testing.T) {
	if got := DefaultPalette(-5); got != "#c43e0c" {
		t.Fatalf("DefaultPalette(-5) = %q", got)
	}
	if got := DefaultPalette(1); got != "#2563eb" {
		t.Fatalf("DefaultPalette(1) = %q", got)
	}
	if got := DefaultPalette(8); got != DefaultPalette(0) {
		t.Fatalf("DefaultPalette(8) = %q, want wrap to %q", got, DefaultPalette(0))
	}
}

func TestAccessRolePermissions(t *testing.T) {
	cases := []struct {
		role  AccessRole
		write bool
		share bool
	}{
		{RoleOwner, true, true},
		{RoleEditor, true, false},
		{RoleViewer, false, false},
		{AccessRole("unknown"), false, false},
	}
	for _, tc := range cases {
		if got := tc.role.CanWrite(); got != tc.write {
			t.Errorf("%s.CanWrite() = %v, want %v", tc.role, got, tc.write)
		}
		if got := tc.role.CanShare(); got != tc.share {
			t.Errorf("%s.CanShare() = %v, want %v", tc.role, got, tc.share)
		}
	}
}
