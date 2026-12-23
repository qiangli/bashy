package agentos

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestNarrowProfile(t *testing.T) {
	tests := []struct {
		name        string
		parent      []string
		child       []string
		want        []string
		wantErr     bool
		errContains string
	}{
		{
			name:   "narrows to requested subset in child order",
			parent: []string{"read", "write", "delete"},
			child:  []string{"read", "delete"},
			want:   []string{"read", "delete"},
		},
		{
			name:   "preserves child order regardless of parent order",
			parent: []string{"read", "write", "delete"},
			child:  []string{"delete", "read"},
			want:   []string{"delete", "read"},
		},
		{
			name:   "child equal to parent",
			parent: []string{"read", "write"},
			child:  []string{"read", "write"},
			want:   []string{"read", "write"},
		},
		{
			name:   "single name",
			parent: []string{"read"},
			child:  []string{"read"},
			want:   []string{"read"},
		},
		{
			name:        "nil parent is missing",
			parent:      nil,
			child:       []string{"read"},
			wantErr:     true,
			errContains: "missing",
		},
		{
			name:        "nil child is missing",
			parent:      []string{"read"},
			child:       nil,
			wantErr:     true,
			errContains: "missing",
		},
		{
			name:        "both nil is missing",
			parent:      nil,
			child:       nil,
			wantErr:     true,
			errContains: "missing",
		},
		{
			name:   "explicit empty child denies all",
			parent: []string{"read", "write"},
			child:  []string{},
			want:   []string{},
		},
		{
			name:   "explicit empty parent and child denies all",
			parent: []string{},
			child:  []string{},
			want:   []string{},
		},
		{
			name:        "explicit empty parent rejects any request",
			parent:      []string{},
			child:       []string{"read"},
			wantErr:     true,
			errContains: "expands",
		},
		{
			name:        "duplicate name in parent rejected",
			parent:      []string{"read", "write", "read"},
			child:       []string{"read"},
			wantErr:     true,
			errContains: "duplicate",
		},
		{
			name:        "duplicate name in parent rejected even when child denies all",
			parent:      []string{"read", "read"},
			child:       []string{},
			wantErr:     true,
			errContains: "duplicate",
		},
		{
			name:        "duplicate name in child rejected",
			parent:      []string{"read", "write"},
			child:       []string{"write", "read", "write"},
			wantErr:     true,
			errContains: "duplicate",
		},
		{
			name:        "child expansion rejected",
			parent:      []string{"read"},
			child:       []string{"read", "write"},
			wantErr:     true,
			errContains: "expands",
		},
		{
			name:        "child name absent from parent rejected",
			parent:      []string{"read"},
			child:       []string{"admin"},
			wantErr:     true,
			errContains: "expands",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parentBefore := slices.Clone(tt.parent)
			childBefore := slices.Clone(tt.child)

			got, err := narrowProfile(tt.parent, tt.child)

			if tt.wantErr {
				if err == nil {
					t.Fatalf("narrowProfile(parent=%v, child=%v) = %v, %v; want error containing %q", tt.parent, tt.child, got, err, tt.errContains)
				}
				if got != nil {
					t.Fatalf("narrowProfile(parent=%v, child=%v) returned %v with error; want nil result (fail closed)", tt.parent, tt.child, got)
				}
				if !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error = %q; want it to contain %q", err.Error(), tt.errContains)
				}
			} else {
				if err != nil {
					t.Fatalf("narrowProfile(parent=%v, child=%v) = %v, %v; want no error", tt.parent, tt.child, got, err)
				}
				if got == nil {
					t.Fatalf("narrowProfile(parent=%v, child=%v) = nil, %v; want non-nil result", tt.parent, tt.child, err)
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("narrowProfile(parent=%v, child=%v) = %v; want %v", tt.parent, tt.child, got, tt.want)
				}
				if len(got) > 0 {
					saved := got[0]
					got[0] = "agentos.alias.probe"
					if !reflect.DeepEqual(tt.child, childBefore) || !reflect.DeepEqual(tt.parent, parentBefore) {
						t.Errorf("writing to the result changed an input; result aliases input storage")
					}
					got[0] = saved
				}
			}

			if !reflect.DeepEqual(tt.parent, parentBefore) {
				t.Errorf("parent mutated: got %v, want %v", tt.parent, parentBefore)
			}
			if !reflect.DeepEqual(tt.child, childBefore) {
				t.Errorf("child mutated: got %v, want %v", tt.child, childBefore)
			}
		})
	}
}
