package fixtures

// HTTPReply preserves denial bodies as well as successful vendor replies.
type HTTPReply struct {
	Status      int
	ContentType string
	Body        string
}

type TeamEdit struct {
	Vendor, Field, Value string
}

var TeamEdits = map[string]TeamEdit{
	"wish-B":       {"codex", "about", "The support group welcomes runners of every pace."},
	"wish-C":       {"agy", "contact", "Ask the club organizer at the Saturday run."},
	"owner-shapes": {"claude", "dues_note", "The club covers coffee after the run."},
	"parallel-B":   {"codex", "about", "The support group runs together every Sunday."},
	"parallel-C":   {"agy", "contact", "Ask the club organizer at the Sunday run."},
}
