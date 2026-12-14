#include "hooks.h"

extern void linenoiseGoCompletionCallbackHook(const char *, linenoiseCompletions *);
extern char * linenoiseGoHintCallbackHook(const char *, int *, int *);

void linenoiseSetupCompletionCallbackHook() {
	linenoiseSetCompletionCallback(linenoiseGoCompletionCallbackHook);
}

void linenoiseSetupHintCallbackHook() {
	linenoiseSetHintsCallback(linenoiseGoHintCallbackHook);

	// Hints are allocated by C.CString (malloc), so libc free releases them
	linenoiseSetFreeHintsCallback(free);
}
