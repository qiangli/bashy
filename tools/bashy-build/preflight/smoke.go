package main

import (
	"strings"
)

func fixtureProbes(calls []invocation) []probe {
	fixture := func(body string) string {
		return `scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
cd "$scratch"
` + body
	}
	probes := []probe{
		{label: "Containerfile filesystem operations", body: fixture(`mkdir -p home opt
install -d home/tree
install -m 0755 /bashy opt/bashy
ln -s opt/bashy bashy-link
chmod 0755 opt/bashy
chown -R "$(id -u):$(id -g)" home
mv opt/bashy opt/renamed
test -x opt/renamed
rm -rf home`)},
		{label: "Containerfile gzip tar and sha256 flags", body: fixture(`mkdir unpack
printf '%s\n' fixture > member
sha256sum member > SHA256SUMS
tar -czf fixture.tar.gz member
tar -C unpack -xzf fixture.tar.gz
tar -tzf fixture.tar.gz
cp SHA256SUMS unpack/
cd unpack
sha256sum -c - < SHA256SUMS`)},
		{label: "Containerfile xz tar flags", body: fixture(`mkdir unpack
printf '%s\n' fixture > member
tar -cJf fixture.tar.xz member
tar -C unpack -xJf fixture.tar.xz
test "$(cat unpack/member)" = fixture`)},
		{label: "C launcher compiler flags", body: fixture(`printf '%s\n' 'int main(void) { return 0; }' > main.c
cc -x c -std=c11 -O2 -Wall -Wextra -Werror -o launcher main.c
./launcher`)},
	}
	probes = append(probes, probe{label: "release git commands", body: fixture(`/bashy git init
printf 'fixture\n' > file
/bashy git add file
/bashy git config user.name Preflight
/bashy git config user.email preflight@example.invalid
/bashy git commit -m fixture
test -z "$(/bashy git -C "$PWD" status --porcelain)"
test "$(/bashy git rev-parse --is-inside-work-tree)" = true
test -n "$(/bashy git rev-parse --short=7 HEAD)"
test -n "$(/bashy git rev-parse --abbrev-ref HEAD)"
test -n "$(/bashy git show -s --format=%cI HEAD)"
test -n "$(/bashy git log -1 --format=%H)"
test -n "$(date -d "$(/bashy git log -1 --format=%cI)" +%s)"`)})
	needs := map[string]bool{}
	for _, call := range calls {
		req, route, args := call.command()
		if req == "git" && len(route) > 0 && route[0] == "submodule" {
			needs["git submodule"] = true
		}
		for _, arg := range args {
			needs[req+" "+strings.SplitN(arg, "=", 2)[0]] = true
		}
	}
	for _, install := range []struct{ abbrev, long, idFlag string }{
		{"-o", "--owner", "-u"}, {"-g", "--group", "-g"},
	} {
		if needs["install "+install.abbrev] || needs["install "+install.long] {
			probes = append(probes, probe{label: "install " + install.abbrev, body: fixture(
				"install " + install.abbrev + " \"$(id " + install.idFlag + ")\" -m 0755 /bashy installed\ntest -x installed")})
		}
	}
	if needs["git -B"] || needs["git --force-branch"] {
		probes = append(probes, probe{label: "git checkout -B", body: fixture(`/bashy git init
printf 'fixture\n' > file
/bashy git add file
/bashy git config user.name Preflight
/bashy git config user.email preflight@example.invalid
/bashy git commit -m fixture
/bashy git checkout -B pinned HEAD
test "$(/bashy git rev-parse --abbrev-ref HEAD)" = pinned`)})
	}
	if needs["git submodule"] {
		probes = append(probes, probe{label: "git submodule", body: fixture(`/bashy git init
/bashy git submodule status`)})
	}
	return probes
}
