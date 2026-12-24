module github.com/qiangli/bashy/optional

go 1.27.0

toolchain go1.27.5

// Adapter wrappers watch this file for rebuilds. Invalidate cached binaries
// built before the shared runner preserved child exit statuses.

require (
	dario.cat/mergo v1.0.2 // indirect
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2 // indirect
	github.com/Microsoft/go-winio v0.6.2 // indirect
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/aofei/backoff v1.2.0 // indirect
	github.com/atotto/clipboard v0.1.4 // indirect
	github.com/aymanbagabas/go-pty v0.2.3 // indirect
	github.com/blevesearch/mmap-go v1.2.0 // indirect
	github.com/cenkalti/backoff/v5 v5.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/cloudflare/circl v1.6.3 // indirect
	github.com/creack/pty v1.1.24 // indirect
	github.com/creack/pty/v2 v2.0.1 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/emirpasic/gods v1.18.1 // indirect
	github.com/go-git/gcfg v1.5.1-0.20230307220236-3a3c6141e376 // indirect
	github.com/go-git/go-billy/v5 v5.9.2 // indirect
	github.com/go-git/go-git/v5 v5.19.3 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/golang/groupcache v0.0.0-20241129210726-2c02b8208cf8 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/goproxy/goproxy v0.27.0 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.30.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/itchyny/gojq v0.12.19 // indirect
	github.com/itchyny/timefmt-go v0.1.8 // indirect
	github.com/jbenet/go-context v0.0.0-20150711004518-d14ea06fba99 // indirect
	github.com/kevinburke/ssh_config v1.6.0 // indirect
	github.com/klauspost/compress v1.20.2 // indirect
	github.com/ledongthuc/pdf v0.0.0-20250511090121-5959a4027728 // indirect
	github.com/lufia/plan9stats v0.0.0-20251013123823-9fd1530e3ec3 // indirect
	github.com/modelcontextprotocol/go-sdk v1.8.0 // indirect
	github.com/nguyenthenguyen/docx v0.0.0-20230621112118-9c8e795a11db // indirect
	github.com/odvcencio/gotreesitter v0.16.0 // indirect
	github.com/opencontainers/go-digest v1.0.0 // indirect
	github.com/opencontainers/image-spec v1.1.1 // indirect
	github.com/pjbgf/sha1cd v0.7.0 // indirect
	github.com/power-devops/perfstat v0.0.0-20240221224432-82ca36839d55 // indirect
	github.com/qiangli/gfy v0.0.0-20261121101804-aab4f6fad5be // indirect
	github.com/qiangli/yoke/pkg/core v0.0.0-20261223225806-fe23e869f637 // indirect
	github.com/qiangli/yoke/pkg/llmgw v0.0.0-20261223225806-fe23e869f637 // indirect
	github.com/qiangli/yoke/pkg/provider v0.0.0-20261223225806-fe23e869f637 // indirect
	github.com/richardlehane/mscfb v1.0.8 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/sabhiram/go-gitignore v0.0.0-20210923224102-525f6e181f06 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/sergi/go-diff v1.4.0 // indirect
	github.com/shirou/gopsutil/v4 v4.26.6 // indirect
	github.com/skeema/knownhosts v1.3.2 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/tklauser/go-sysconf v0.3.16 // indirect
	github.com/tklauser/numcpus v0.11.0 // indirect
	github.com/tklauser/ps v0.0.5-0.20260804061010-39c4acb07b31 // indirect
	github.com/u-root/u-root v0.16.0 // indirect
	github.com/ulikunitz/xz v0.5.16 // indirect
	github.com/xanzy/ssh-agent v0.3.3 // indirect
	github.com/xuri/efp v0.0.1 // indirect
	github.com/xuri/excelize/v2 v2.11.1-0.20260911060113-ea12859e43c6 // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	go.etcd.io/bbolt v1.5.0 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel v1.47.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc v1.47.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp v1.47.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.47.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.47.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp v1.47.0 // indirect
	go.opentelemetry.io/otel/log v1.47.0 // indirect
	go.opentelemetry.io/otel/metric v1.47.0 // indirect
	go.opentelemetry.io/otel/sdk v1.47.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.47.0 // indirect
	go.opentelemetry.io/otel/trace v1.47.0 // indirect
	go.opentelemetry.io/proto/otlp v1.11.0 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/mod v0.42.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/oauth2 v0.37.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20260928230214-8a89bd6388cc // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260928230214-8a89bd6388cc // indirect
	google.golang.org/grpc v1.83.2 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gopkg.in/warnings.v0 v0.1.2 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	oras.land/oras-go/v2 v2.7.0 // indirect
)

// Bashy is built on github.com/qiangli/bash, the fork of mvdan.cc/sh carrying
// the Bash 5.3, POSIX and Bash# interpreter patches (relocated from
// github.com/qiangli/sh). It resolves as an ordinary versioned module; inside
// the dhnt umbrella go.work selects the live ../bash sibling.

// Dependency replaces are not transitive: keep the embedded awk on the same
// immutable POSIX formatter and ERE-backend fork pinned by coreutils.
replace github.com/benhoyt/goawk => github.com/qiangli/coreutils/third_party/goawk v0.0.0-20261217083259-697871a54b90

replace github.com/jaegertracing/jaeger => github.com/qiangli/jaeger v0.0.0-20260426223533-5aaa7eb1f040

replace github.com/perses/perses => github.com/qiangli/perses v0.0.0-20260426190059-de437951b5e6

replace github.com/ergochat/readline => github.com/qiangli/readline v0.1.4-0.20261121101804-6ed12265d8dd

replace github.com/ollama/ollama => github.com/qiangli/ollama v0.0.0-20261016181410-b0d0bbba93ab

// Podman embed: bashy mounts yoke's in-process podman engine, which consumes
// the qiangli/podman fork + the pkg/oci wrapper. Cross-module replaces don't
// propagate from yoke's go.mod, so bashy (the main module) restates them.
replace go.podman.io/podman/v6 => github.com/qiangli/podman/v6 v6.0.0-20261013004941-fa029d9c82fb

// yoke's files panel uses the maintained File Browser (module
// github.com/gtsteffaniak/filebrowser/backend) via the qiangli/filebrowser-quantum
// fork's fbembed branch. Bumping it must also update
// internal/agentos/src_mount.go.
replace github.com/gtsteffaniak/filebrowser/backend => github.com/qiangli/filebrowser-quantum/backend v0.0.0-20261115042727-40f3c84d55a9

// gotreesitter: pinned local fork of upstream v0.16.0 (../gotreesitter,
// hosted as qiangli/gotreesitter, module path kept as upstream's) with the
// five non-permissive grammars deleted at the byte level — caddy,
// disassembly, ebnf, jq (GPL-3.0) and nim (MPL-2.0); the other 201 are
// attributed in yoke/THIRD_PARTY_GRAMMARS.md. Upstream has no exclusion
// mechanism that removes embedded bytes, and the path replace also redirects
// the transitive qiangli/gfy -> odvcencio imports, which a module-path rename
// could not reach. Restated here because yoke's replace is not transitive.
// Fork provenance and re-sync policy: ../gotreesitter/FORK.md.
replace github.com/odvcencio/gotreesitter => github.com/qiangli/gotreesitter v0.0.0-20261121101804-5522e72a297d

replace modernc.org/sqlite => github.com/qiangli/sqlite v1.50.2-0.20261018085128-5fb52bf328cb

replace github.com/qiangli/ycode/examples/genie v0.0.0 => github.com/qiangli/ycode/examples/genie v0.0.0-20261223172724-f65c4e6d7b7e

// viper v1.4.0 (via the umbrella workspace) requires the pre-split monolithic
// github.com/ugorji/go v1.1.4, which still contains the codec package that
// gin imports from github.com/ugorji/go/codec v1.3.1 — an ambiguous import in
// workspace builds with bashy_engines. v1.2.14 of the root module no longer
// carries codec. Version-scoped so standalone builds are unaffected.
replace github.com/ugorji/go v1.1.4 => github.com/ugorji/go v1.2.14

// S488: cross-module replacements are not inherited from yoke or Outpost.
// Keep the shipped engine, file manager, and mesh on their permissive forks.
replace github.com/go-git/go-billy/v5 => github.com/qiangli/yoke/external/go-billy v0.0.0-20261223225806-fe23e869f637

replace github.com/hashicorp/go-multierror => github.com/qiangli/yoke/external/multierror v0.0.0-20261223225806-fe23e869f637

replace github.com/hashicorp/errwrap => github.com/qiangli/yoke/external/errwrap v0.0.0-20261223225806-fe23e869f637

replace github.com/hashicorp/yamux => github.com/qiangli/yamux v0.1.0

replace github.com/libp2p/go-yamux/v5 => github.com/qiangli/yamux/v5 v5.0.1-0.20261121101804-2fc3d8a5d2f2

replace github.com/cyphar/filepath-securejoin => github.com/qiangli/yoke/external/securejoin v0.0.0-20261223225806-fe23e869f637

// S407.6: all shell, utility, and background-job routes link the lazy MIT
// fork so TUI-only width tables are built only when a width is queried.
replace github.com/mattn/go-runewidth => github.com/qiangli/yoke/external/runewidth v0.0.0-20261223225806-fe23e869f637

require (
	github.com/qiangli/bash v0.0.0-20261219014452-14c66c82b02c
	github.com/qiangli/bashy/custom v0.0.0-00010101000000-000000000000
	github.com/qiangli/coreutils v0.0.0-20261221145356-8c85563050df
	github.com/qiangli/yoke v0.0.0-20261223225806-fe23e869f637
	github.com/spf13/cobra v1.10.2
	github.com/spf13/pflag v1.0.10
)

// custom/ and optional/ are sibling nested modules in the same bashy repo
// (never published independently): the adapter and toolshortcut mechanisms
// are retained under custom/ (Sprint 749 M3), and optional/ reaches them
// only through the non-internal bridge packages custom/adapter and
// custom/toolshortcut. A local path replace is the only way to satisfy
// this under GOWORK=off, which AssertStandaloneDeps's leak check uses.
replace github.com/qiangli/bashy/custom => ../custom

// yoke requires yoke/pkg/oci at the zero version through a local replace,
// which does not reach consumers; pin it like the other yoke modules.
replace github.com/qiangli/yoke/pkg/oci => github.com/qiangli/yoke/pkg/oci v0.0.0-20261223225806-fe23e869f637
