package main

import "syscall"

func statAtime(st *syscall.Stat_t) (int64, int64) { return st.Atimespec.Sec, st.Atimespec.Nsec }
