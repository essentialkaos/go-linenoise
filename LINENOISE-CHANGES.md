# Local changes to vendored linenoise

This file records every change made to the vendored upstream linenoise
sources in this repository. Read it before importing a new upstream
version: the local patch below must be reapplied or re-evaluated.

## Scope

| File | Local changes |
|------|---------------|
| `linenoise.c` | Yes, see [Patch 1](#patch-1-bounded-utf-8-decoder), [Patch 2](#patch-2-defensive-clamps) and [Patch 3](#patch-3-insert-only-the-bytes-actually-read) |
| `linenoise.h` | None. Byte-identical to the imported upstream header |

The files `utf8.c` and `utf8.h` were removed in the import. UTF-8 handling
is now internal to `linenoise.c`, so `linenoiseSetEncodingFunctions` no
longer exists. This is upstream behaviour, not a local change.

## Upstream baseline

- Upstream project: <https://github.com/antirez/linenoise>
- The imported header is `VERSION 1.0` and carries antirez and Pieter
  Noordhuis copyright notices.
- Imported from upstream commit `a473823d74b93eab2ba83480df16ed37617493f2`
  (2026-05-01), the commit that last modified both files. The pristine
  checksums below were checked against that commit's versions of
  `linenoise.c` and `linenoise.h`, so the import is byte-for-byte upstream.
- Pristine import checksums (before local patches):
  - `linenoise.c` sha256 `4bc28faf2a46ccaea11d07aa056e21aa2e9a748b4dc6962346a3f658593103a8`
  - `linenoise.h` sha256 `5f94c6295e3b62e0f8b4b62b0a2f351433d0b6b21029607aec0c9abbc60acff7`
- Patched `linenoise.c` sha256 `4bd54898266bee3b3a75716385dc43a33c7b0f26a9a15b8475815343921893c4`

## Local patches

### Patch 1: bounded UTF-8 decoder

**Problem.** `utf8DecodeChar` decided the sequence length from the lead
byte and read continuation bytes without any bound. A sequence truncated
by the end of the buffer caused two failures:

- It read past the end of the buffer. The Go wrapper passes buffers
  allocated at exactly `len+1` by `C.CString`, so the over-read touched
  heap memory outside the allocation.
- It returned a length past the end of the line. In `size_t` arithmetic
  this wrapped in `linenoiseEditDelete` (`l->len-l->pos-clen`), so
  `memmove` copied about 2^64 bytes and crashed. The same wrap affected
  `linenoiseEditMoveRight` and the trim loop in `refreshSingleLine`.

This is reachable from Go: `AddHistory` and `LoadHistory` accept non-UTF-8
text, for example a Latin-1 history file. Pressing Up, Left and Delete on
such a line triggers the crash.

**Change.** The decoder takes the number of bytes it may read. A sequence
that does not fit is consumed one byte at a time, and its lead byte is
returned as the codepoint. All six call sites now pass the remaining
length of their own buffer:

- `utf8DecodeChar(s, avail, len)`: new `avail` parameter. Returns with
  `*len = 0` when `avail == 0`. Returns with `*len = 1` when
  `utf8ByteLen(*s) > avail`. Otherwise it behaves as before.
- `utf8DecodePrev`: `pos - i`.
- `utf8NextCharLen`: `len - curpos` (three call sites, the two loop
  decodes and the first decode).
- `utf8StrWidth`: `len - i`.
- `utf8SingleCharWidth`: `len`.

### Patch 2: defensive clamps

Clamps guard against a wrapped size even if a future decoder change
misbehaves. With Patch 1 in place they should never fire, because the
decoder can no longer return a length past the buffer.

- `linenoiseEditNextLen`: clamp the decoder result to `l->len - pos`.
- `linenoiseEditPrevLen`: clamp the decoder result to `pos`.
- `linenoiseEditDelete`: clamp `clen` to `l->len - l->pos` before
  `linenoiseAdjustFoldsAfterDelete` and `memmove`.

Fold-range early returns in `NextLen` and `PrevLen` are not changed.

### Patch 3: insert only the bytes actually read

**Problem.** In the default branch of `linenoiseEditFeed`, the remaining
bytes of a multi-byte UTF-8 sequence are read one at a time. A short
`read()` left `utf8len` at the full sequence length, so the insert included
uninitialised bytes from the `utf8[4]` stack array. This leaked stack
contents into the edit buffer. It is not a memory-safety fault.

**Change.** `utf8` is zero-initialised. A `utf8count` counter starts at 1 and
is incremented for each byte actually read. `linenoiseEditInsert` receives
`utf8count` instead of `utf8len`. The read loop is otherwise unchanged, and
`EINTR` is still not retried.

### Full diff against the pristine import

Apply with `patch -p1` against the pristine import. The hunks are
mechanical, so a manual reapply is also straightforward.

```diff
--- a/linenoise.c
+++ b/linenoise.c
@@ -163,11 +163,22 @@
 }
 
 /* Decode a UTF-8 sequence starting at 's' into a Unicode codepoint.
- * Returns the codepoint value. Assumes valid UTF-8 encoding. */
-static uint32_t utf8DecodeChar(const char *s, size_t *len) {
+ * At most 'avail' bytes are read from 's'. A sequence truncated by 'avail'
+ * is not decoded: only its lead byte is consumed and returned.
+ * Returns the codepoint value and sets *len to the number of bytes consumed. */
+static uint32_t utf8DecodeChar(const char *s, size_t avail, size_t *len) {
     unsigned char *p = (unsigned char *)s;
     uint32_t cp;
 
+    if (avail == 0) {
+        *len = 0;
+        return 0;
+    }
+    if ((size_t)utf8ByteLen(*s) > avail) {
+        *len = 1;
+        return *p;
+    }
+
     if ((*p & 0x80) == 0) {
         *len = 1;
         return *p;
@@ -243,7 +254,7 @@
     } while (i > 0 && (pos - i) < 4 && ((unsigned char)buf[i] & 0xC0) == 0x80);
     *cplen = pos - i;
     size_t dummy;
-    return utf8DecodeChar(buf + i, &dummy);
+    return utf8DecodeChar(buf + i, pos - i, &dummy);
 }
 
 /* Given a buffer and a position, return the byte length of the grapheme
@@ -316,7 +327,7 @@
 
     /* Get the first codepoint. */
     size_t cplen;
-    uint32_t cp = utf8DecodeChar(buf + curpos, &cplen);
+    uint32_t cp = utf8DecodeChar(buf + curpos, len - curpos, &cplen);
     total += cplen;
     curpos += cplen;
 
@@ -325,14 +336,14 @@
     /* Consume any extending characters that follow. */
     while (curpos < len) {
         size_t nextlen;
-        uint32_t nextcp = utf8DecodeChar(buf + curpos, &nextlen);
+        uint32_t nextcp = utf8DecodeChar(buf + curpos, len - curpos, &nextlen);
 
         if (isZWJ(nextcp) && curpos + nextlen < len) {
             /* ZWJ: include it and the following character. */
             total += nextlen;
             curpos += nextlen;
             /* Get the character after ZWJ. */
-            nextcp = utf8DecodeChar(buf + curpos, &nextlen);
+            nextcp = utf8DecodeChar(buf + curpos, len - curpos, &nextlen);
             total += nextlen;
             curpos += nextlen;
             continue;  /* Check for more extending after the joined char. */
@@ -443,7 +454,7 @@
 
     while (i < len) {
         size_t clen;
-        uint32_t cp = utf8DecodeChar(s + i, &clen);
+        uint32_t cp = utf8DecodeChar(s + i, len - i, &clen);
 
         /* Skip ANSI CSI escape sequences entirely: they produce no
          * glyph, so they must not contribute to the display width.
@@ -479,7 +490,7 @@
 static int utf8SingleCharWidth(const char *s, size_t len) {
     if (len == 0) return 0;
     size_t clen;
-    uint32_t cp = utf8DecodeChar(s, &clen);
+    uint32_t cp = utf8DecodeChar(s, len, &clen);
     return utf8CharWidth(cp);
 }
 
@@ -1065,6 +1076,7 @@
  * a folded range, the whole hidden range is skipped by one cursor movement. */
 static size_t linenoiseEditNextLen(struct linenoiseState *l, size_t pos) {
     struct linenoiseFolds fs;
+    size_t clen;
     int j;
 
     if (linenoiseGetRenderFolds(l,&fs)) {
@@ -1073,13 +1085,18 @@
                 return fs.fold[j].end - fs.fold[j].start;
         }
     }
-    return utf8NextCharLen(l->buf,pos,l->len);
+
+    /* Guard against a truncated UTF-8 sequence running past the buffer end. */
+    clen = utf8NextCharLen(l->buf,pos,l->len);
+    if (clen > l->len - pos) clen = l->len - pos;
+    return clen;
 }
 
 /* Return the number of bytes to move left from pos. If pos is at the end of a
  * folded range, the whole hidden range is skipped by one cursor movement. */
 static size_t linenoiseEditPrevLen(struct linenoiseState *l, size_t pos) {
     struct linenoiseFolds fs;
+    size_t clen;
     int j;
 
     if (linenoiseGetRenderFolds(l,&fs)) {
@@ -1088,7 +1105,11 @@
                 return fs.fold[j].end - fs.fold[j].start;
         }
     }
-    return utf8PrevCharLen(l->buf,pos);
+
+    /* Guard against a truncated UTF-8 sequence running before the buffer start. */
+    clen = utf8PrevCharLen(l->buf,pos);
+    if (clen > pos) clen = pos;
+    return clen;
 }
 
 /* Add a fold range, keeping the array sorted by start offset. */
@@ -1618,6 +1639,9 @@
 void linenoiseEditDelete(struct linenoiseState *l) {
     if (l->len > 0 && l->pos < l->len) {
         size_t clen = linenoiseEditNextLen(l, l->pos);
+
+        /* Guard against a truncated UTF-8 sequence running past the buffer end. */
+        if (clen > l->len - l->pos) clen = l->len - l->pos;
         linenoiseAdjustFoldsAfterDelete(l,l->pos,clen);
         memmove(l->buf+l->pos, l->buf+l->pos+clen, l->len-l->pos-clen);
         l->len -= clen;
@@ -2035,17 +2059,21 @@
          * of a multi-byte UTF-8 character, read the remaining bytes to
          * complete the sequence before inserting. */
         {
-            char utf8[4];
+            char utf8[4] = {0};
             int utf8len = utf8ByteLen(c);
+            int utf8count = 1;
             utf8[0] = c;
             if (utf8len > 1) {
-                /* Read remaining bytes of the UTF-8 sequence. */
+                /* Read remaining bytes of the UTF-8 sequence. Only the bytes
+                 * actually read are inserted, so a short read never inserts
+                 * uninitialised bytes. */
                 int i;
                 for (i = 1; i < utf8len; i++) {
                     if (read(l->ifd, utf8+i, 1) != 1) break;
+                    utf8count++;
                 }
             }
-            if (linenoiseEditInsert(l, utf8, utf8len)) return NULL;
+            if (linenoiseEditInsert(l, utf8, utf8count)) return NULL;
         }
         break;
     case CTRL_U: /* Ctrl+u, delete the whole line. */
```

## Known upstream issues not patched

These were found while reviewing the import. They are upstream behaviour
and are left as they are. Revisit them when updating upstream.

- **Trim loop underflow.** In `refreshSingleLine`, the loop
  `while (pwidth + poscol >= l->cols)` executes `pos -= clen`. If the
  prompt is at least as wide as the terminal, `pos` can underflow. When
  `len` is 0, `clen` is 0 and the loop makes no progress. The pre-import
  tree had the same loop shape. Found by reading the code, not reproduced.
- **Key-code debugging loop does not exit on EOF.** `linenoisePrintKeyCodes`
  runs `if (nread <= 0) continue;`. While stdin is in raw mode, EOF or a
  read error therefore spins without blocking, and the function never
  returns. The Go wrapper `PrintKeyCodes` documents this, but the loop is
  not fixed.
- **Stale comment in `linenoiseHistoryLoad`.** The comment says a missing
  file returns 0. The code returns -1. `LoadHistory` in the Go wrapper
  returns an error in that case.
- **History file format.** `linenoiseHistorySave` writes embedded newlines
  as `\r`, and `linenoiseHistoryLoad` converts them back. History files
  are therefore not byte-compatible with earlier versions. A literal CR in
  an old entry loads as a newline.

## Wrapper adaptations

These files are not vendored upstream, but they depend on the C API and
must be re-checked on every import:

- `hooks.c`: `linenoiseSetupHintCallbackHook` no longer calls
  `linenoiseSetEncodingFunctions`. It calls
  `linenoiseSetFreeHintsCallback(free)`. Hints come from `C.CString`,
  which is `malloc`-based, so libc `free` is correct. Without this call
  the hint is never freed and leaks on every refresh.
- `linenoise_testhelpers.go`: a test-only shim that calls the hook callbacks
  and frees their C allocations. It depends on the hook signatures in
  `linenoise.go`, so keep it in step with them.
- `hooks.h`: the `utf8.h` include was removed.
- `linenoise.go`: the `utf8.h` include was removed. `Line` releases the
  returned buffer with `C.linenoiseFree`, which is the documented API.

## Checklist for the next upstream import

1. Replace `linenoise.c` and `linenoise.h` with the new upstream files.
   Record the new upstream commit and checksums in this file.
2. Reapply Patch 1, Patch 2 and Patch 3 with `patch -p1`, or by hand. Check
   that the function names still match: `utf8DecodeChar`, `utf8DecodePrev`,
   `utf8NextCharLen`, `utf8StrWidth`, `utf8SingleCharWidth`,
   `linenoiseEditNextLen`, `linenoiseEditPrevLen`, `linenoiseEditDelete`,
   and the multi-byte default branch of `linenoiseEditFeed`.
3. Re-check the wrapper adaptations above against the new C API.
4. Check the known issues list. Remove entries that upstream has fixed.
5. Run the repository gates through `make`, so that `CGO_ENABLED=1` is set:
   `make vet`, `make test`, and `gcc -fsyntax-only -Wall -Wextra linenoise.c`.
   `make test` does not exercise the pty paths. If the decoder changed
   upstream, check Patch 1 with a standalone harness that compares the
   patched build against the pristine import.
