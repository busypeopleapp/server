package initnotlast

func init() {}

func ExportedAfter() {} // want `function "ExportedAfter" should be declared before init\(\)`

func unexportedAfter() {} // want `function "unexportedAfter" should be declared before init\(\)`
