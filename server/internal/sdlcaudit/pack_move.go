package sdlcaudit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SlotPair is a slot in two versions of one file.
type SlotPair struct {
	Before, After Slot
	Similarity    float64
}

// MoveReport says what became of the slots of the earlier version.
type MoveReport struct {
	Kept     []Binding  // of the new version
	Pairs    []SlotPair // every slot that was found again
	Reworded []SlotPair
	Added    []Slot
	Removed  []Slot
}

const (
	sameWording  = 0.85
	sameLength   = 0.6
	maxNearPairs = 4_000_000 // comparisons of one pair of files
)

var (
	plainNumber = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	// limitWords change what a sentence demands however small they are.
	limitWords = strings.Split("không|chưa|cấm|trừ|ngoại trừ|bắt buộc|tối đa|tối thiểu|ít nhất|nhiều nhất|tất cả|hoặc|và|trước|sau|trên|dưới|lớn hơn|nhỏ hơn|not|never|no|must|without|except|at least|at most|all|any|or|and|before|after|above|below", "|")
	comparison = strings.NewReplacer("<", " < ", ">", " > ", "≥", " ≥ ", "≤", " ≤ ", "%", " % ")
)

// limits lists the numbers and limiting words of a text in order. Two texts with different
// limits are two requirements, however alike they look.
func limits(s string) []string {
	var out []string
	out = append(out, plainNumber.FindAllString(s, -1)...)
	words := " " + strings.Join(strings.Fields(comparison.Replace(normalize(s))), " ") + " "
	type hit struct {
		at   int
		word string
	}
	var hits []hit
	for _, w := range append(slices.Clone(limitWords), "<", ">", "≥", "≤", "%") {
		for at := 0; ; {
			i := strings.Index(words[at:], " "+w+" ")
			if i < 0 {
				break
			}
			hits = append(hits, hit{at + i, w})
			at += i + len(w) + 1
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.word, b.word)) })
	for _, h := range hits {
		out = append(out, h.word)
	}
	return out
}

// similarity is the Ratcliff-Obershelp ratio of two texts.
func similarity(a, b string) float64 {
	x, y := []rune(a), []rune(b)
	if len(x)+len(y) == 0 {
		return 1
	}
	return 2 * float64(commonRunes(x, y)) / float64(len(x)+len(y))
}

func commonRunes(a, b []rune) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	at := map[rune][]int{}
	for i, r := range b {
		at[r] = append(at[r], i)
	}
	bestA, bestB, best := 0, 0, 0
	run := map[int]int{}
	for i, r := range a {
		next := map[int]int{}
		for _, j := range at[r] {
			n := run[j-1] + 1
			next[j] = n
			if n > best {
				bestA, bestB, best = i-n+1, j-n+1, n
			}
		}
		run = next
	}
	if best == 0 {
		return 0
	}
	return best + commonRunes(a[:bestA], b[:bestB]) + commonRunes(a[bestA+best:], b[bestB+best:])
}

// couldMatch is an upper bound of similarity that is cheap to compute.
func couldMatch(a, b string) bool {
	count := map[rune]int{}
	n := 0
	for _, r := range a {
		count[r]++
		n++
	}
	common := 0
	for _, r := range b {
		n++
		if count[r] > 0 {
			count[r]--
			common++
		}
	}
	return float64(2*common) >= sameWording*float64(n)
}

// MoveBindings finds the slots of an earlier version in a new one and carries their
// meanings over. A slot whose text changed keeps its meaning and is marked "reworded".
func MoveBindings(old []Binding, before, after []Slot) MoveReport {
	pairs := pairSlots(before, after)
	r := MoveReport{Kept: []Binding{}, Pairs: pairs, Added: []Slot{}, Removed: []Slot{}}
	from, to := map[string]bool{}, map[string]bool{}
	for _, p := range pairs {
		from[p.Before.ID], to[p.After.ID] = true, true
		if p.Similarity < 1 {
			r.Reworded = append(r.Reworded, p)
		}
		b, ok := bindingOf(old, p.Before.ID)
		if !ok {
			continue
		}
		b.Slot = p.After.ID
		if p.Similarity < 1 && b.State == "ok" {
			b.State = "reworded"
		}
		if b.By != "override" {
			b.By = "moved"
		}
		r.Kept = append(r.Kept, b)
	}
	for _, s := range before {
		if !from[s.ID] {
			r.Removed = append(r.Removed, s)
		}
	}
	for _, s := range after {
		if !to[s.ID] {
			r.Added = append(r.Added, s)
		}
	}
	return r
}

func pairSlots(before, after []Slot) []SlotPair {
	usedOld, usedNew := make([]bool, len(before)), make([]bool, len(after))
	match := make(map[int]int, len(before)) // old index -> new index
	score := map[int]float64{}
	take := func(i, j int, s float64) { usedOld[i], usedNew[j], match[i], score[i] = true, true, j, s }

	group := func(slots []Slot, used []bool, key func(Slot) string) map[string][]int {
		out := map[string][]int{}
		for i, s := range slots {
			if !used[i] {
				out[key(s)] = append(out[key(s)], i)
			}
		}
		return out
	}
	// 1. The same text in the same context.
	olds, news := group(before, usedOld, Slot.signature), group(after, usedNew, Slot.signature)
	keys := slices.Sorted(maps.Keys(olds))
	for _, k := range keys {
		if len(olds[k]) == 1 && len(news[k]) == 1 {
			take(olds[k][0], news[k][0], 1)
		}
	}
	tables := tableMap(before, after, match)
	for _, k := range keys { // twins are told apart by the table they are in, then by order
		for _, strict := range []bool{true, false} {
			for _, i := range olds[k] {
				if usedOld[i] {
					continue
				}
				for _, j := range news[k] {
					if usedNew[j] {
						continue
					}
					was, is := before[i].Table, after[j].Table
					if before[i].Kind == "table" {
						was, is = before[i].ID, after[j].ID
					}
					if tables[was] == is || !strict && tables[was] == "" {
						take(i, j, 1)
						break
					}
				}
			}
		}
	}
	// 2. The same text under another heading, when there is only one candidate.
	byLabel := func(s Slot) string { return s.Kind + "\x00" + normalize(s.Label) }
	olds, news = group(before, usedOld, byLabel), group(after, usedNew, byLabel)
	for _, k := range slices.Sorted(maps.Keys(olds)) {
		if len(olds[k]) == 1 && len(news[k]) == 1 {
			take(olds[k][0], news[k][0], 1)
		}
	}
	// 3. Nearly the same text, the closest first.
	type near struct {
		i, j int
		s    float64
	}
	var list []near
	left := 0
	texts := make([]string, len(after))
	for j, s := range after {
		texts[j] = normalize(s.Label)
	}
	for i, o := range before {
		if usedOld[i] || o.Kind == "table" && o.Label == "" {
			continue
		}
		a := normalize(o.Label)
		n := len([]rune(a))
		bounds := limits(o.Label)
		for j, s := range after {
			if usedNew[j] || s.Kind != o.Kind {
				continue
			}
			if left++; left > maxNearPairs {
				break
			}
			m := len([]rune(texts[j]))
			if float64(min(n, m)) < sameLength*float64(max(n, m)) || !couldMatch(a, texts[j]) {
				continue
			}
			if v := similarity(a, texts[j]); v >= sameWording && slices.Equal(bounds, limits(s.Label)) {
				list = append(list, near{i, j, v})
			}
		}
	}
	slices.SortStableFunc(list, func(a, b near) int { return cmp.Compare(b.s, a.s) })
	for _, c := range list {
		if usedOld[c.i] || usedNew[c.j] {
			continue
		}
		// The same words in two contexts are two places; which one is meant is not known.
		if c.s == 1 && (len(olds[byLabel(before[c.i])]) > 1 || len(news[byLabel(after[c.j])]) > 1) && similarity(normalize(before[c.i].Context), normalize(after[c.j].Context)) < sameWording {
			continue
		}
		if c.s == 1 {
			c.s = 0.999
		}
		take(c.i, c.j, c.s)
	}
	out := make([]SlotPair, 0, len(match))
	for _, i := range slices.Sorted(maps.Keys(match)) {
		out = append(out, SlotPair{before[i], after[match[i]], score[i]})
	}
	return out
}

// tableMap tells which table of the new version is which old one, by the slots they share.
func tableMap(before, after []Slot, match map[int]int) map[string]string {
	votes := map[string]map[string]int{}
	for i, j := range match {
		a, b := before[i].Table, after[j].Table
		if before[i].Kind == "table" {
			a, b = before[i].ID, after[j].ID
		}
		if a == "" || b == "" {
			continue
		}
		if votes[a] == nil {
			votes[a] = map[string]int{}
		}
		votes[a][b]++
	}
	out := map[string]string{}
	taken := map[string]bool{}
	for _, a := range slices.Sorted(maps.Keys(votes)) {
		best := ""
		for _, b := range slices.Sorted(maps.Keys(votes[a])) {
			if !taken[b] && (best == "" || votes[a][b] > votes[a][best]) {
				best = b
			}
		}
		if best != "" {
			out[a], taken[best] = best, true
		}
	}
	return out
}

const convertTimeout = 60 * time.Second

// convertOld turns a file of an old format into one the tool reads. Without a converter on
// the machine the reason is returned.
func convertOld(file, outDir string) (string, error) {
	to := ".xlsx"
	if hasExt(file, ".doc") {
		to = ".docx"
	}
	bin, err := exec.LookPath("soffice")
	if err != nil {
		return "", fmt.Errorf("format %s needs LibreOffice, which is not installed; save the file as %s", filepath.Ext(file), to)
	}
	ctx, cancel := context.WithTimeout(context.Background(), convertTimeout)
	defer cancel()
	home, err := os.MkdirTemp("", "audit-soffice")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(home)
	cmd := exec.CommandContext(ctx, bin, "-env:UserInstallation=file://"+home, "--headless", "--convert-to", to[1:], "--outdir", outDir, file)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("the file could not be converted: %s", clip(strings.TrimSpace(string(out)), 200))
	}
	name := filepath.Join(outDir, strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))+to)
	if _, err := os.Stat(name); err != nil {
		return "", errors.New("the file could not be converted")
	}
	return name, nil
}
