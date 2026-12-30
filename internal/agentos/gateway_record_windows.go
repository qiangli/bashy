//go:build windows

package agentos

func isRecordPipeFD(int) bool { return false }
