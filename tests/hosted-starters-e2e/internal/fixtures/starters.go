// Package fixtures describes fixed, offline edits to shipped starter data.
package fixtures

type Starter struct {
	Name, File, Original, Endpoint, Schema string
}

var Starters = []Starter{
	{"today", "view.json", "", "view.json", ""},
	{"artisan", "studio.json", "Sam Rivera", "artisan.json", "dhnt.artisan/v1"},
	{"professional", "practice.json", "Alex Moreno", "pro.json", "dhnt.professional/v1"},
	{"storefront", "catalog.json", "Ceramic planter", "catalog.json", "dhnt.storefront/v1"},
	{"household", "household.json", "The Lane Street home", "household.json", "dhnt.household/v1"},
	{"club", "club.json", "Riverside Morning Runners", "club.json", "dhnt.club/v1"},
}

var Vendors = []string{"codex", "claude", "agy"}

func (s Starter) Changed(role string) string { return "Hosted " + s.Name + " " + role }
