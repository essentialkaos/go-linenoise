//go:build cgo

// Package linenoise wraps the linenoise library (https://github.com/antirez/linenoise).
package linenoise

// ///////////////////////////////////////////////////////////////////////////////// //

// #include <stdlib.h>
// #include "linenoise.h"
// #include "hooks.h"
import "C"

// ///////////////////////////////////////////////////////////////////////////////// //

import (
	"errors"
	"fmt"
	"math"
	"unsafe"
)

// ///////////////////////////////////////////////////////////////////////////////// //

// CompletionHandler provides possible completions for the given input.
type CompletionHandler func(input string) []string

// HintHandler provides a hint for the user input.
type HintHandler func(input string) string

// ///////////////////////////////////////////////////////////////////////////////// //

// ErrKillSignal is returned by Line() when the user quits the prompt.
// This occurs when the user enters ctrl+C, or ctrl+D on an empty line.
var ErrKillSignal = errors.New("prompt was quit with a kill signal")

// ///////////////////////////////////////////////////////////////////////////////// //

// complHandler is a completion handler function
var complHandler CompletionHandler = emptyCompletionHandler

// hintHandler is hint handler function
var hintHandler HintHandler = emptyHintHandler

var (
	// hintColor contains hint color ANSI code (dark grey by default)
	hintColor uint8 = 90

	// hintBold contains flag for bold hints
	hintBold bool
)

// maskMode contains mask mode flag. Completions and hints are not computed while it is set
var maskMode bool

// ///////////////////////////////////////////////////////////////////////////////// //

var emptyCompletionHandler = func(_ string) []string { return nil }
var emptyHintHandler = func(_ string) string { return "" }

// ///////////////////////////////////////////////////////////////////////////////// //

// Line displays given string and returns line from user input.
//
// Line returns ErrKillSignal when the user presses ctrl+C, or ctrl+D on an empty
// line. Any other case where linenoise returns no line also yields ErrKillSignal.
// A panic raised by a CompletionHandler or HintHandler is not recovered.
// The package is not safe for concurrent use.
func Line(prompt string) (string, error) {
	promptCString := C.CString(prompt)
	resultCString := C.linenoise(promptCString)

	C.free(unsafe.Pointer(promptCString))

	defer C.linenoiseFree(unsafe.Pointer(resultCString))

	if resultCString == nil {
		return "", ErrKillSignal
	}

	result := C.GoString(resultCString)

	return result, nil
}

// AddHistory adds a line to history. Returns non-nil error on failure
func AddHistory(line string) error {
	lineCString := C.CString(line)
	res := C.linenoiseHistoryAdd(lineCString)

	C.free(unsafe.Pointer(lineCString))

	if res != 1 {
		return errors.New("could not add line to history")
	}

	return nil
}

// SetHistoryCapacity changes the maximum length of history. Returns non-nil error on failure
func SetHistoryCapacity(capacity int) error {
	if capacity < 1 || capacity > math.MaxInt32 {
		return fmt.Errorf("history capacity must be between 1 and %d", math.MaxInt32)
	}

	res := C.linenoiseHistorySetMaxLen(C.int(capacity))

	if res != 1 {
		return errors.New("could not set history max len")
	}

	return nil
}

// SaveHistory saves the history to the file with the given filename. Returns non-nil error on failure
func SaveHistory(filename string) error {
	filenameCString := C.CString(filename)
	res := C.linenoiseHistorySave(filenameCString)

	C.free(unsafe.Pointer(filenameCString))

	if res != 0 {
		return errors.New("could not save history to file")
	}

	return nil
}

// LoadHistory loads from file with given filename. Returns non-nil error on failure
func LoadHistory(filename string) error {
	filenameCString := C.CString(filename)
	res := C.linenoiseHistoryLoad(filenameCString)

	C.free(unsafe.Pointer(filenameCString))

	if res != 0 {
		return errors.New("could not load history from file")
	}

	return nil
}

// Clear clears the screen
func Clear() {
	C.linenoiseClearScreen()
}

// SetMultiline sets linenoise to multiline or single line.
// In multiline mode the user input will be wrapped to a new line when the length exceeds the amount of available rows in the terminal.
func SetMultiline(enable bool) {
	if enable {
		C.linenoiseSetMultiLine(1)
	} else {
		C.linenoiseSetMultiLine(0)
	}
}

// SetMaskMode sets mask mode. When it is enabled, instead of the input that the user
// is typing, the terminal will just display a corresponding number of asterisks,
// like "****". This is useful for passwords and other secrets that should not
// be displayed.
//
// While mask mode is enabled, the CompletionHandler and HintHandler are not called,
// so no completion or hint is produced.
func SetMaskMode(enable bool) {
	maskMode = enable

	if enable {
		C.linenoiseMaskModeEnable()
	} else {
		C.linenoiseMaskModeDisable()
	}
}

// SetCompletionHandler sets the CompletionHandler to be used for completion (using the Tab key).
//
// You can pass nil as the handler to remove the previously set handler
func SetCompletionHandler(h CompletionHandler) {
	if h == nil {
		complHandler = emptyCompletionHandler
		return
	}

	complHandler = h
}

// SetHintHandler sets the HintHandler to be used for input hints
//
// You can pass nil as the handler to remove the previously set handler
func SetHintHandler(h HintHandler) {
	if h == nil {
		hintHandler = emptyHintHandler
		return
	}

	hintHandler = h
}

// SetHintColor sets hint text color to the color with the given ANSI code.
//
// Color codes: https://github.com/essentialkaos/fmtc/wiki#816-colors
func SetHintColor(color uint8, bold bool) error {
	if color < 30 || color > 97 || (color > 37 && color < 90) {
		return fmt.Errorf("%d is not a valid ANSI color code", color)
	}

	hintColor, hintBold = color, bold

	return nil
}

// PrintKeyCodes puts linenoise in key codes debugging mode.
// Press keys and key combinations to see key codes. Type 'quit' at any time to exit.
// PrintKeyCodes blocks until user enters 'quit'.
//
// If stdin is not a terminal, PrintKeyCodes prints its banner and returns at once.
// If reading stdin fails or reaches EOF while in raw mode, PrintKeyCodes does not
// return: it keeps retrying the read without blocking.
// The package is not safe for concurrent use.
func PrintKeyCodes() {
	C.linenoisePrintKeyCodes()
}

// ///////////////////////////////////////////////////////////////////////////////// //

// init inits callbacks
func init() {
	C.linenoiseSetupCompletionCallbackHook()
	C.linenoiseSetupHintCallbackHook()
}

//export linenoiseGoCompletionCallbackHook
func linenoiseGoCompletionCallbackHook(input *C.char, completions *C.linenoiseCompletions) {
	// Completions are not computed in mask mode because the input may be a secret
	if maskMode {
		completions.len = 0
		return
	}

	completionsSlice := complHandler(C.GoString(input))
	completionsLen := len(completionsSlice)
	completions.len = C.size_t(completionsLen)

	if completionsLen == 0 {
		return
	}

	cvecSize := C.size_t(completionsLen) * C.size_t(unsafe.Sizeof((*C.char)(nil)))
	cvec := C.malloc(cvecSize)
	cvecSlice := unsafe.Slice((**C.char)(cvec), completionsLen)

	for i, str := range completionsSlice {
		cvecSlice[i] = C.CString(str)
	}

	completions.cvec = (**C.char)(cvec)
}

//export linenoiseGoHintCallbackHook
func linenoiseGoHintCallbackHook(input *C.char, color *C.int, bold *C.int) *C.char {
	// Hints are not computed in mask mode because the input may be a secret
	if maskMode {
		return nil
	}

	hintText := hintHandler(C.GoString(input))

	if hintText == "" {
		return nil
	}

	*color = C.int(hintColor)

	if hintBold {
		*bold = C.int(1)
	} else {
		*bold = C.int(0)
	}

	return C.CString(hintText)
}
