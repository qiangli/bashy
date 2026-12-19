package recipe

// The gate host must see every row, even when the runner stops at the
// first failure. Domains and the records the tracker manages are data.
var PublishedApps = [...]struct{ App, Need, First, Next, Record, Wish string }{
	{"college", "College tracker for Franklin High School", "Early application deadline", "Financial aid deadline", "Transcript submitted", "Remind me when aid opens"},
	{"recruiter", "Recruiter pipeline", "Phone screen", "Interview panel", "Reference checked", "Group candidates by interview stage"},
	{"grants", "Grant tracker", "Letter of intent", "Proposal deadline", "Budget approved", "Alert me to revised grant dates"},
}
var PublishedStages = [...]string{"publish", "discover_join", "install_record", "update", "wish_consult", "effects", "delist"}

func PublishedCases() []string {
	names := []string{"build", "cold_start"}
	for _, row := range PublishedApps {
		for _, stage := range PublishedStages {
			names = append(names, row.App+"/"+stage)
		}
	}
	return names
}

func PublishedReleases() []string {
	tags := []string{"tracker/publish"}
	for _, row := range PublishedApps {
		for _, step := range []string{"publish", "update", "effects"} {
			tags = append(tags, row.App+"/"+step)
		}
	}
	return tags
}
