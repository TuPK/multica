package sdlcaudit

import "maps"

type InventoryDiff struct {
	Added   []Item       `json:"added"`
	Removed []Item       `json:"removed"`
	Changed []ItemChange `json:"changed"`
}

type ItemChange struct {
	Before Item `json:"before"`
	After  Item `json:"after"`
}

// DiffInventories compares by kind and key. A moved line is not a change.
func DiffInventories(base, target Inventory) InventoryDiff {
	d := InventoryDiff{Added: []Item{}, Removed: []Item{}, Changed: []ItemChange{}}
	old := map[string]Item{}
	for _, i := range base.Items {
		old[i.Kind+"\x00"+i.Key] = i
	}
	for _, i := range target.Items {
		k := i.Kind + "\x00" + i.Key
		before, ok := old[k]
		delete(old, k)
		switch {
		case !ok:
			d.Added = append(d.Added, i)
		case !maps.Equal(before.Detail, i.Detail):
			d.Changed = append(d.Changed, ItemChange{before, i})
		}
	}
	for _, i := range base.Items {
		if _, gone := old[i.Kind+"\x00"+i.Key]; gone {
			d.Removed = append(d.Removed, i)
		}
	}
	return d
}
