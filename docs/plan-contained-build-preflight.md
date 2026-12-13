# Contained build preflight

Inventory commands from the shell drivers, Containerfile steps, the Go release
driver (`tools/release/dist*.go`, read with `go/parser`) and relevant DAG targets. Compare Bashy commands with the shipped atlas
and applet help from the executable that will run them. Use local fixtures to
exercise commands whose help cannot establish behavior.

Before a roll, distribution build or contained fixed-point gate, check locked
inputs, source provenance, the runner, and the preloaded module cache. Run
independent checks after failures and block the requested operation if any
check fails. Verify this contract with package tests and fake engine responses.
