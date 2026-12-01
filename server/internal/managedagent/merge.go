package managedagent

// MergeRows folds rows that share a key into the first row with that key, and
// keeps first-seen order. Usage endpoints call it after hiding a model: rows that
// differ only by the hidden model become identical, and the key must cover every
// dimension that remains. merge adds src into dst. The input slice is not modified.
func MergeRows[T any, K comparable](rows []T, key func(T) K, merge func(dst *T, src T)) []T {
	out := make([]T, 0, len(rows))
	at := make(map[K]int, len(rows))
	for _, row := range rows {
		k := key(row)
		if i, ok := at[k]; ok {
			merge(&out[i], row)
			continue
		}
		at[k] = len(out)
		out = append(out, row)
	}
	return out
}

// MaskModels blanks the model of each row that hide selects, then folds the rows
// that became identical. blank clears the model on one row. It runs on a copy, so
// the input slice is not modified.
func MaskModels[T any, K comparable](rows []T, hide func(T) bool, blank func(*T), key func(T) K, merge func(dst *T, src T)) []T {
	masked := make([]T, len(rows))
	copy(masked, rows)
	for i := range masked {
		if hide(masked[i]) {
			blank(&masked[i])
		}
	}
	return MergeRows(masked, key, merge)
}
