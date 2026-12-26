package fixtures

import (
	"os"
	"path/filepath"
)

// Adapter names and their module/cache namespace. Keep runner and setup identical.
var Adapters = map[string]string{
	"fetch": "yoke", "schedule": "yoke", "profile": "yoke",
	"chat": "yoke", "meet": "yoke", "inbox": "yoke",
	"todo": "yoke", "sprint": "yoke", "share": "yoke", "paired-host": "yoke",
}

var Diagnostics = filepath.Join(os.TempDir(), "hse-delegate.log")
