package naming

import "testing"

func TestCompareFolderNames(t *testing.T) {
	names := []string{"中文", "Zeta", "apple", "2024", "あいう", "欧美", "Beta", "国产"}
	want := []string{"2024", "apple", "Beta", "Zeta", "国产", "欧美", "中文", "あいう"}
	// insertion sort with CompareFolderNames
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && CompareFolderNames(names[j], names[j-1]) < 0; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("order = %v, want %v", names, want)
		}
	}
}
