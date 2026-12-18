package mainnotfirst

func ExportedFunc() {}

func main() {} // want `function "main" should be the first function in the file`

func unexportedFunc() {}
