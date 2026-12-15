package main

import (
	"os"
	"testing"

	"github.com/davisbuilds/engram/internal/testhome"
)

const runAsCLI = "ENGRAM_TEST_RUN_AS_CLI"

func TestMain(m *testing.M) {
	if os.Getenv(runAsCLI) == "1" {
		main()
		return
	}
	testhome.Main(m)
}
