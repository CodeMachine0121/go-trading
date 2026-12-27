package main

// exceptionVo is a function or method that may stand although it is used in one place only.
type exceptionVo struct {
	// function is its folder, its type if it is a method, and its name, as the findings write them.
	function string
	reason   string
}

// agreedExceptions are those the owner agreed to. A new one needs the owner's word and a reason of its own; one that is no
// longer needed fails the check. Nothing stands here any more as a function that was there before the check, and CI counts
// the entries whose reason is the name baseline so that none comes back.
var agreedExceptions = []exceptionVo{
	{function: "cmd/server.registerFeatures", reason: "the composition root: main calls it once, the tests call it to mount the whole program"},
}
