package bad

func unexportedFirst() {}

func ExportedAfter() {} // want `exported function "ExportedAfter" should be declared before unexported function "unexportedFirst"`

func unexportedSecond() {}

func ExportedLast() {} // want `exported function "ExportedLast" should be declared before unexported function "unexportedFirst"`
