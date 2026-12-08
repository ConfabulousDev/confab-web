package session

import (
	"slices"
	"testing"
)

// TestNewParamBuilder_PlaceholderNumbering pins that the seed args take
// $1..$len(first) and the first add() continues right after them, including
// the zero-seed case (first add is $1).
func TestNewParamBuilder_PlaceholderNumbering(t *testing.T) {
	cases := []struct {
		name      string
		first     []any
		wantFirst string // placeholder returned by the first add()
	}{
		{name: "no seed args starts at $1", first: nil, wantFirst: "$1"},
		{name: "one seed arg is $1", first: []any{int64(7)}, wantFirst: "$2"},
		{name: "two seed args are $1 and $2", first: []any{"session-id", int64(7)}, wantFirst: "$3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pb := newParamBuilder(tc.first...)
			if got := pb.add("x"); got != tc.wantFirst {
				t.Fatalf("first add() placeholder = %q, want %q", got, tc.wantFirst)
			}
			want := append(slices.Clone(tc.first), "x")
			if !slices.Equal(pb.args, want) {
				t.Errorf("args = %v, want %v (seed args first, in order)", pb.args, want)
			}
		})
	}
}

// TestParamBuilder_AddIsSequential pins that successive add() calls number
// placeholders consecutively after the seed args.
func TestParamBuilder_AddIsSequential(t *testing.T) {
	pb := newParamBuilder("a")
	got := []string{pb.add("b"), pb.add("c"), pb.addArray([]string{"d"})}
	want := []string{"$2", "$3", "$4"}
	if !slices.Equal(got, want) {
		t.Errorf("placeholders = %v, want %v", got, want)
	}
	if len(pb.args) != 4 {
		t.Errorf("len(args) = %d, want 4", len(pb.args))
	}
}
