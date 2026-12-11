package fixtures

// Adapter names and their module/cache namespace. Keep runner and setup identical.
var Adapters = map[string]string{
	"jq": "optional", "sha256sum": "optional",
	"fetch": "yoke", "schedule": "yoke", "profile": "yoke",
	"chat": "yoke", "meet": "yoke", "inbox": "yoke",
	"todo": "yoke", "sprint": "yoke", "share": "yoke", "paired-host": "yoke",
}

const Diagnostics = "/tmp/hse-delegate.log"
