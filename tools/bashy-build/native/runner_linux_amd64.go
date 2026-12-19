package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func room(path string) error {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return err
	}
	if st.Bavail*uint64(st.Bsize) < 10<<30 {
		return fmt.Errorf("native-build scratch below 10 GiB free")
	}
	return nil
}

func run(c config, args []string) (result error) {
	if len(args) > 0 {
		if len(args) != 7 || args[0] != "init" || os.Getpid() != 1 || os.Getppid() != 0 || os.Geteuid() != 0 {
			return fmt.Errorf("invalid namespace init")
		}
		return enter(args[1], args[2], args[3], args[4], args[5], args[6])
	}
	if os.Geteuid() == 0 || os.Geteuid() != os.Getuid() || os.Getegid() != os.Getgid() {
		return fmt.Errorf("requires an ordinary unprivileged account")
	}
	if err := c.validate(); err != nil {
		return err
	}
	// A fresh sibling of the destination avoids crossing filesystems at publish.
	work, err := os.MkdirTemp(filepath.Dir(c.Output), ".native-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(work); err != nil {
			result = fmt.Errorf("cleanup %s: %w (build result %v)", work, err, result)
		}
	}()
	if err = room(work); err != nil {
		return err
	}
	work, err = filepath.Abs(work)
	if err != nil {
		return err
	}
	root := filepath.Join(work, "root")
	scratch := filepath.Join(work, "scratch")
	for _, dir := range []string{root, scratch} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/proc/self/exe", "init", root, scratch, c.Source, c.Modules, c.SDK, c.Bashy)
	cmd.Env = environment(c.Commit)
	// Copy output over pipes. Do not expose the caller's terminal or file handles.
	cmd.Stdout = struct{ io.Writer }{os.Stdout}
	cmd.Stderr = struct{ io.Writer }{os.Stderr}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  unix.CLONE_NEWUSER | unix.CLONE_NEWNET | unix.CLONE_NEWNS | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC | unix.CLONE_NEWPID | unix.CLONE_NEWCGROUP,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		Pdeathsig:   syscall.SIGKILL,
	}
	// Killing PID 1 ends all descendants, including orphaned compiler jobs.
	done := make(chan error, 1)
	go func() { runtime.LockOSThread(); defer runtime.UnlockOSThread(); done <- cmd.Run() }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
wait:
	for {
		select {
		case err = <-done:
			break wait
		case <-tick.C:
			if e := room(work); e != nil {
				cancel()
				<-done
				return e
			}
		}
	}
	if err != nil {
		return fmt.Errorf("isolated build failed (no fallback): %w", err)
	}
	artifact := filepath.Join(scratch, "bashy-linux-amd64")
	fi, err := os.Lstat(artifact)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0111 == 0 || fi.Size() == 0 {
		return fmt.Errorf("invalid artifact")
	}
	sum, err := fileDigest(artifact)
	if err != nil {
		return err
	}
	if err = os.Link(artifact, c.Output); err != nil {
		return err
	}
	fmt.Printf("native-build: commit=%s sha256=%s go_tree=%s\n", c.Commit, sum, c.SDKDigest)
	return nil
}

func bind(src, dst string, dir, ro, device bool) error {
	if dir {
		if err := os.MkdirAll(dst, 0755); err != nil {
			return err
		}
	} else {
		if err := os.WriteFile(dst, nil, 0600); err != nil {
			return err
		}
	}
	// Nonrecursive bind deliberately omits nested mounts.
	if err := unix.Mount(src, dst, "", unix.MS_BIND, ""); err != nil {
		return fmt.Errorf("bind %s: %w", dst, err)
	}
	flags := uintptr(unix.MS_BIND | unix.MS_REMOUNT | unix.MS_NOSUID)
	if ro {
		flags |= unix.MS_RDONLY
	}
	if !device {
		flags |= unix.MS_NODEV
	}
	if err := unix.Mount("", dst, "", flags, ""); err != nil {
		return fmt.Errorf("restrict %s: %w", dst, err)
	}
	return nil
}

func enter(root, scratch, src, mod, sdk, bashy string) error {
	// All setup and the final exec must use the same OS thread.
	runtime.LockOSThread()
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return err
	}
	if err := unix.Sethostname([]byte("builder")); err != nil {
		return err
	}
	if err := unix.Mount("tmpfs", root, "tmpfs", unix.MS_NODEV|unix.MS_NOSUID, "size=1m,mode=0755"); err != nil {
		return err
	}
	if err := os.Chdir(root); err != nil {
		return err
	}
	for _, dir := range []string{"bin", "dev", "proc"} {
		if err := os.Mkdir(dir, 0755); err != nil {
			return err
		}
	}
	for _, target := range []string{"bin/bashy", "bin/sh"} {
		if err := os.Symlink("/bashy", target); err != nil {
			return err
		}
	}
	for _, b := range []struct {
		from, to     string
		dir, ro, dev bool
	}{
		{src, "work", true, true, false}, {mod, "modules", true, true, false}, {sdk, "usr/local/go", true, true, false},
		{bashy, "bashy", false, true, false}, {scratch, "tmp", true, false, false},
		{"/dev/null", "dev/null", false, false, true}, {"/dev/urandom", "dev/urandom", false, true, true},
	} {
		if err := bind(b.from, b.to, b.dir, b.ro, b.dev); err != nil {
			return err
		}
	}
	if err := unix.Mount("proc", "proc", "proc", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "subset=pid"); err != nil {
		return fmt.Errorf("private process view: %w", err)
	}
	if err := unix.PivotRoot(".", "."); err != nil {
		return err
	}
	if err := unix.Unmount(".", unix.MNT_DETACH); err != nil {
		return err
	}
	if err := os.Chdir("/work"); err != nil {
		return err
	}
	if err := unix.Mount("", "/", "", unix.MS_REMOUNT|unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOSUID, ""); err != nil {
		return err
	}
	for _, p := range []string{"/", "/work", "/modules", "/usr/local/go", "/bashy", "/proc"} {
		var st unix.Statfs_t
		if err := unix.Statfs(p, &st); err != nil {
			return err
		}
		if st.Flags&unix.ST_RDONLY == 0 {
			return fmt.Errorf("writable input: %s", p)
		}
	}
	if err := unix.CloseRange(3, ^uint(0), unix.CLOSE_RANGE_CLOEXEC); err != nil {
		return err
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	// SECBIT_NOROOT | SECBIT_NOROOT_LOCKED. The mapped UID 0 gets no
	// capabilities on exec and can't acquire setuid/file privileges.
	if err := unix.Prctl(unix.PR_SET_SECUREBITS, 3, 0, 0, 0); err != nil {
		return err
	}
	if err := restrict(); err != nil {
		return err
	}
	for _, family := range []int{unix.AF_INET, unix.AF_INET6, unix.AF_UNIX} {
		if fd, err := unix.Socket(family, unix.SOCK_STREAM, 0); err != unix.EPERM {
			if fd >= 0 {
				unix.Close(fd)
			}
			return fmt.Errorf("socket restriction unavailable for family %d: %v", family, err)
		}
	}
	fmt.Fprintln(os.Stderr, "native-build: read-only inputs and socket denials verified")
	return unix.Exec("/bashy", []string{"bashy", "-c", buildScript}, environment(os.Getenv("CANDIDATE")))
}
