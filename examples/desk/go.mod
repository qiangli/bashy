module github.com/qiangli/bashy/examples/desk

go 1.27.0

toolchain go1.27.4

require github.com/qiangli/yoke v0.0.0-20261208190318-8d4f46ce3fda

require (
	github.com/qiangli/yoke/pkg/core v0.0.0-20261208190318-8d4f46ce3fda // indirect
	github.com/qiangli/yoke/pkg/llmgw v0.0.0-20261208190318-8d4f46ce3fda // indirect
	github.com/qiangli/yoke/pkg/oci v0.0.0-20261208190318-8d4f46ce3fda // indirect
	github.com/qiangli/yoke/pkg/provider v0.0.0-20261208190318-8d4f46ce3fda // indirect
)

replace github.com/ollama/ollama => github.com/qiangli/ollama v0.0.0-20261016181410-b0d0bbba93ab

replace github.com/qiangli/yoke/pkg/core => github.com/qiangli/yoke/pkg/core v0.0.0-20261207232920-f5bfbb007ca5

replace github.com/qiangli/yoke/pkg/llmgw => github.com/qiangli/yoke/pkg/llmgw v0.0.0-20261207232920-f5bfbb007ca5

replace github.com/qiangli/yoke/pkg/oci => github.com/qiangli/yoke/pkg/oci v0.0.0-20261207232920-f5bfbb007ca5

replace github.com/qiangli/yoke/pkg/provider => github.com/qiangli/yoke/pkg/provider v0.0.0-20261207232920-f5bfbb007ca5

// yoke's files panel uses the maintained File Browser (module
// github.com/gtsteffaniak/filebrowser/backend) via the qiangli/filebrowser-quantum
// fork's fbembed branch. Bumping it must also update
// internal/agentos/src_mount.go.
replace github.com/gtsteffaniak/filebrowser/backend => github.com/qiangli/filebrowser-quantum/backend v0.0.0-20261115042727-40f3c84d55a9
