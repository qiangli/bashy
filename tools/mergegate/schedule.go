package main

import (
	"encoding/base64"
	"fmt"

	"regexp"
	"strings"
)

// scheduleCommand renders a single Windows OpenSSH command. The script travels
// as data, avoiding interpolation by either cmd.exe or PowerShell.
func scheduleCommand(get func(string) string) (string, error) {
	mode := get("GATE_SETUP_MODE")
	if mode == "" {
		mode = "check"
	}
	if mode != "install" && mode != "check" {
		return "", fmt.Errorf("GATE_SETUP_MODE must be check or install")
	}
	var config strings.Builder
	fmt.Fprintf(&config, "$mode='%s'\n", mode)
	const pathPattern = "^/[a-zA-Z0-9._/-]+$"
	for _, v := range []struct{ key, name, pattern string }{
		{"GATE_WSL_DISTRO", "distro", "^[a-zA-Z0-9][a-zA-Z0-9._-]*$"},
		{"GATE_WORK_ROOT", "root", pathPattern},
		{"GATE_POLLER", "poller", pathPattern},
		{"GATE_RUNNER_SOURCE", "source", pathPattern},
		{"GATE_RUNNER_SHA256", "digest", "^[a-fA-F0-9]{64}$"},
	} {
		value := get(v.key)
		if !regexp.MustCompile(v.pattern).MatchString(value) || strings.Contains(value+"/", "/../") {
			return "", fmt.Errorf("missing or invalid %s", v.key)
		}
		fmt.Fprintf(&config, "$%s='%s'\n", v.name, value)
	}
	payload := base64.StdEncoding.EncodeToString([]byte(config.String() + scheduleScript))
	cmd := `powershell.exe -NoProfile -NonInteractive -Command "& ([scriptblock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + payload + `'))))"`
	if len(cmd) > 8191 {
		return "", fmt.Errorf("scheduled task command exceeds Windows shell limit")
	}
	return cmd, nil
}

const scheduleScript = `# Input variables are supplied by the manager DAG from private configuration.
$ErrorActionPreference = 'Stop'
$name = 'Bashy-Merge-Gate'
$wsl = "$env:SystemRoot\System32\wsl.exe"
$runner = "$root/runner/bashy"
$prefix = "-d $distro --exec"
$arguments = "$prefix /usr/bin/env -u BASHY_MERGE_GATE_STATUS_TOKEN_FILE PATH=$root/runner BASHY=$runner $poller once -root $root -bashy $runner -status-token-file="
if ($mode -eq 'install') {
    $old = Get-ScheduledTask -TaskName $name -TaskPath '\' -ErrorAction SilentlyContinue
    if ($old -and $old.State -eq 'Running') { throw 'Wait for the active poll to finish' }
    & $wsl -d $distro --exec $poller prepare -root $root -bashy $source -sha256 $digest
    if ($LASTEXITCODE -ne 0) { throw 'Failed to prepare the verified runner' }
    $action = New-ScheduledTaskAction -Execute $wsl -Argument $arguments
    $trigger = New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(1) -RepetitionInterval (New-TimeSpan -Minutes 5)
    $settings = New-ScheduledTaskSettingsSet -MultipleInstances IgnoreNew -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Hours 9)
    Register-ScheduledTask -TaskName $name -TaskPath '\' -Action $action -Trigger $trigger -Settings $settings -Force | Out-Null
}
$task = Get-ScheduledTask -TaskName $name -TaskPath '\'
if ($task.State -eq 'Disabled' -or $task.Actions.Count -ne 1 -or $task.Actions[0].Execute -ne $wsl -or
    $task.Actions[0].Arguments -cne $arguments -or $task.Settings.MultipleInstances -ne 'IgnoreNew' -or
    $task.Triggers.Count -ne 1 -or !$task.Triggers[0].Enabled -or $task.Triggers[0].Repetition.Interval -ne 'PT5M') {
    throw 'Scheduled task drift'
}
& $wsl -d $distro --exec $poller health -root $root -sha256 $digest
if ($LASTEXITCODE -ne 0) { throw 'Gate unhealthy. Inspect the WSL ledger and gate log. For a new installation rerun check after the first poll completes.' }
`
