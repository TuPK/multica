//go:build race

package main

// Closure indices in handler names differ between race and non-race builds,
// so each build mode has its own exact golden.
const routeTableGolden = "testdata/route_table_race.golden"
