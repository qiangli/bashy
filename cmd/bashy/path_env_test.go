package main

import (
	"slices"
	"testing"
)

func TestRespellPathEnvWindowsPathBecomesOnePATH(t *testing.T) {
	env := []string{`=C:=C:\work`, `SystemRoot=C:\Windows`, `Path=C:\tools;C:\Windows`, `PATHEXT=.COM;.EXE`, `path=C:\other`}
	orig := slices.Clone(env)
	got, changed := respellPathEnv("windows", env)
	want := []string{`=C:=C:\work`, `SystemRoot=C:\Windows`, `PATH=C:\tools;C:\Windows`, `PATHEXT=.COM;.EXE`}
	if !changed || !slices.Equal(got, want) {
		t.Fatalf("respellPathEnv = %q, changed %v; want %q, true", got, changed, want)
	}
	if !slices.Equal(env, orig) {
		t.Fatalf("input env was modified: %q", env)
	}
}

func TestRespellPathEnvAlreadyPATHUnchanged(t *testing.T) {
	env := []string{`SystemRoot=C:\Windows`, `PATH=C:\tools`, `PATHEXT=.COM;.EXE`}
	got, changed := respellPathEnv("windows", env)
	if changed || !slices.Equal(got, env) {
		t.Fatalf("respellPathEnv = %q, changed %v; want unchanged", got, changed)
	}
	if got, changed := respellPathEnv("windows", []string{`A=1`}); changed || !slices.Equal(got, []string{`A=1`}) {
		t.Fatalf("env without a path: got %q, changed %v; want unchanged", got, changed)
	}
}

func TestRespellPathEnvNonWindowsUnchanged(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "freebsd"} {
		env := []string{`Path=/mixed`, `HOME=/home/u`}
		got, changed := respellPathEnv(goos, env)
		if changed || !slices.Equal(got, []string{`Path=/mixed`, `HOME=/home/u`}) {
			t.Fatalf("%s: respellPathEnv = %q, changed %v; want unchanged", goos, got, changed)
		}
	}
}
