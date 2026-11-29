package main

import (
	"os"

	"github.com/qiangli/bashy/custom/adapter"
	"github.com/qiangli/yoke/external/seaweedfs"
)

func main() {
	os.Exit(adapter.RunCobra(seaweedfs.NewSeaweedfsCmd(), "", nil))
}
