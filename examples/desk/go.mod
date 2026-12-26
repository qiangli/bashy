module github.com/qiangli/bashy/examples/desk

go 1.27.0

toolchain go1.27.5

require github.com/qiangli/yoke v0.0.0-20261226102554-2af9aebbb8b8

require (
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/cloudflare/circl v1.6.3 // indirect
	github.com/cyphar/filepath-securejoin v0.7.0 // indirect
	github.com/emirpasic/gods v1.18.1 // indirect
	github.com/go-git/gcfg v1.5.1-0.20230307220236-3a3c6141e376 // indirect
	github.com/go-git/go-billy/v5 v5.9.2 // indirect
	github.com/go-git/go-git/v5 v5.19.3 // indirect
	github.com/jbenet/go-context v0.0.0-20150711004518-d14ea06fba99 // indirect
	github.com/pjbgf/sha1cd v0.7.0 // indirect
	github.com/qiangli/yoke/pkg/core v0.0.0-20261226102554-2af9aebbb8b8 // indirect
	github.com/qiangli/yoke/pkg/llmgw v0.0.0-20261226102554-2af9aebbb8b8 // indirect
	github.com/qiangli/yoke/pkg/oci v0.0.0-20261226102554-2af9aebbb8b8 // indirect
	github.com/qiangli/yoke/pkg/provider v0.0.0-20261226102554-2af9aebbb8b8 // indirect
	github.com/sergi/go-diff v1.4.0 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	gopkg.in/warnings.v0 v0.1.2 // indirect
)

replace github.com/ollama/ollama => github.com/qiangli/ollama v0.0.0-20261016181410-b0d0bbba93ab

replace github.com/qiangli/yoke/pkg/core => github.com/qiangli/yoke/pkg/core v0.0.0-20261226102554-2af9aebbb8b8

replace github.com/qiangli/yoke/pkg/llmgw => github.com/qiangli/yoke/pkg/llmgw v0.0.0-20261226102554-2af9aebbb8b8

replace github.com/qiangli/yoke/pkg/oci => github.com/qiangli/yoke/pkg/oci v0.0.0-20261226102554-2af9aebbb8b8

replace github.com/qiangli/yoke/pkg/provider => github.com/qiangli/yoke/pkg/provider v0.0.0-20261226102554-2af9aebbb8b8

// yoke's files panel uses the maintained File Browser (module
// github.com/gtsteffaniak/filebrowser/backend) via the qiangli/filebrowser-quantum
// fork's fbembed branch. Bumping it must also update
// internal/agentos/src_mount.go.
replace github.com/gtsteffaniak/filebrowser/backend => github.com/qiangli/filebrowser-quantum/backend v0.0.0-20261115042727-40f3c84d55a9
