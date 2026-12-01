package managedagent

import "testing"

func TestIsOperator(t *testing.T) {
	const op = "1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed"
	cases := []struct {
		name     string
		viewer   string
		operator string
		want     bool
	}{
		{"same user", op, op, true},
		{"same user, different case", "1B9D6BCD-BBFD-4B2D-9B5D-AB8DFBBD4BED", op, true},
		{"other member", "00000000-0000-0000-0000-000000000001", op, false},
		{"unset operator matches nobody", op, "", false},
		{"unset operator does not match an empty viewer", "", "", false},
		{"empty viewer", "", op, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsOperator(tc.viewer, tc.operator); got != tc.want {
				t.Fatalf("IsOperator(%q, %q) = %v, want %v", tc.viewer, tc.operator, got, tc.want)
			}
		})
	}
}
