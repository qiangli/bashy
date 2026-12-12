//go:build !darwin && !linux && !windows

package agentos

// Without a process-tree probe the ancestor relationship is unproved, so a
// nested bashy that is not a direct child keeps masking.
func outputProcessLookup() func(int) (outputProc, bool) {
	return func(int) (outputProc, bool) { return outputProc{}, false }
}
