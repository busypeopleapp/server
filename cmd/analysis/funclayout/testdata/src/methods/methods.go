package methods

type MyStruct struct{}

// Methods should be ignored (funcorder handles them).
func (m MyStruct) unexportedMethod() {}

func (m MyStruct) ExportedMethod() {}

// Package-level functions: exported before unexported is fine.
func ExportedFunc() {}

func unexportedFunc() {}
