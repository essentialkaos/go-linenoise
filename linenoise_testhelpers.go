//go:build cgo

// This file is not a test file. The cgo pseudo-package cannot be imported from
// _test.go files, so the tests reach the C-facing hook callbacks through the
// unexported helpers below. Nothing here is exported, and no production code
// calls these helpers.

package linenoise

// #include <stdlib.h>
// #include "linenoise.h"
import "C"

import "unsafe"

// hintResult is what the C side receives from the hint callback
type hintResult struct {
	isNil bool
	text  string
	color int
	bold  int
}

// completionResult is what the C side receives from the completion callback
type completionResult struct {
	length  int
	cvecNil bool
	values  []string
}

// callHintHook calls the hint hook the way linenoise does and copies out what C sees
func callHintHook(input string) hintResult {
	inputCString := C.CString(input)
	defer C.free(unsafe.Pointer(inputCString))

	var color, bold C.int
	hint := linenoiseGoHintCallbackHook(inputCString, &color, &bold)

	if hint == nil {
		return hintResult{isNil: true}
	}

	defer C.free(unsafe.Pointer(hint))

	return hintResult{
		text:  C.GoString(hint),
		color: int(color),
		bold:  int(bold),
	}
}

// callCompletionHook calls the completion hook the way linenoise does, copies out
// the completions and frees the memory allocated by the hook
func callCompletionHook(input string) completionResult {
	inputCString := C.CString(input)
	defer C.free(unsafe.Pointer(inputCString))

	var completions C.linenoiseCompletions
	linenoiseGoCompletionCallbackHook(inputCString, &completions)

	result := completionResult{
		length:  int(completions.len),
		cvecNil: completions.cvec == nil,
	}

	if completions.cvec == nil {
		return result
	}

	cvec := unsafe.Slice(completions.cvec, completions.len)

	for _, str := range cvec {
		result.values = append(result.values, C.GoString(str))
		C.free(unsafe.Pointer(str))
	}

	C.free(unsafe.Pointer(completions.cvec))

	return result
}
