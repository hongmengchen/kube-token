package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestBrandHeaderFits(t *testing.T) {
	for _, tc := range []struct{ w, spare, n int }{{100, 3, 6}, {70, 4, 3}, {100, 2, 3}, {0, 0, 3}} {
		title := "工具 1"
		head := brandHeader(tc.w, tc.spare, title, "status")
		if !strings.Contains(head, title) || !strings.Contains(head, "status") || strings.Count(head, "\n") != tc.n {
			t.Fatalf("header %+v: %q", tc, head)
		}
		for _, row := range strings.Split(strings.TrimSuffix(brandHeader(tc.w, tc.spare), "\n"), "\n") {
			if lipgloss.Width(row) != 2*tc.n {
				t.Fatalf("unexpected cell width for %q", row)
			}
		}
	}
	if strings.Count(brandHeader(80, 5, strings.Repeat("宽", 34)), "\n") != 3 {
		t.Fatal("wide title must keep compact mark")
	}
}
