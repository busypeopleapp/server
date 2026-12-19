package main_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	analyzer "busypeople.tech/server/cmd/analysis/funclayout"
)

func TestFuncLayout(t *testing.T) {
	testdata := analysistest.TestData()
	analysistest.Run(
		t,
		testdata,
		analyzer.Analyzer,
		"good",
		"bad",
		"generated",
		"methods",
		"withinit",
		"initlast",
		"initnotlast",
		"mainfirst",
		"mainnotfirst",
		"mainwithinit",
	)
}
