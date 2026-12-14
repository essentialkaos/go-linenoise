//go:build cgo

package linenoise

// ////////////////////////////////////////////////////////////////////////////////// //

import (
	"math"
	"testing"

	. "github.com/essentialkaos/check"
)

// ////////////////////////////////////////////////////////////////////////////////// //

func Test(t *testing.T) { TestingT(t) }

type LinenoiseSuite struct{}

// ////////////////////////////////////////////////////////////////////////////////// //

var _ = Suite(&LinenoiseSuite{})

// ////////////////////////////////////////////////////////////////////////////////// //

// This is not a real test, is just basic compilation test
func (s *LinenoiseSuite) TestSimple(c *C) {
	c.Assert(ErrKillSignal, NotNil)
}

// This is not a real test, is just basic compilation test
func (s *LinenoiseSuite) TestSetHintColor(c *C) {
	c.Assert(SetHintColor(1, false), NotNil)
	c.Assert(SetHintColor(38, false), NotNil)
	c.Assert(SetHintColor(120, false), NotNil)
	c.Assert(SetHintColor(31, false), IsNil)
	c.Assert(SetHintColor(92, false), IsNil)
}

func (s *LinenoiseSuite) TestNilHandler(c *C) {
	SetCompletionHandler(nil)
	c.Assert(complHandler, NotNil)

	SetHintHandler(nil)
	c.Assert(hintHandler, NotNil)
}

func (s *LinenoiseSuite) TestSetHistoryCapacity(c *C) {
	c.Assert(SetHistoryCapacity(-1), NotNil)
	c.Assert(SetHistoryCapacity(0), NotNil)

	// Computed at run time so it also compiles on 32-bit platforms, where it
	// wraps to a negative value that the lower bound check rejects
	tooLarge := math.MaxInt32
	tooLarge++
	c.Assert(SetHistoryCapacity(tooLarge), NotNil)

	// C.int truncates 1<<32+5 to 5 on 64-bit platforms, so before the upper
	// bound check this value was accepted. int cannot hold it on 32-bit
	// platforms, so the case only runs where int is 64-bit
	if math.MaxInt > math.MaxInt32 {
		truncating := int64(1) << 32
		truncating += 5
		c.Assert(SetHistoryCapacity(int(truncating)), NotNil)
	}

	c.Assert(SetHistoryCapacity(100), IsNil)
}

func (s *LinenoiseSuite) TestMaskModeBlocksHooks(c *C) {
	var hintCalls, completionCalls int

	SetHintHandler(func(input string) string {
		hintCalls++
		return "hint"
	})

	SetCompletionHandler(func(input string) []string {
		completionCalls++
		return []string{"first", "second"}
	})

	defer SetHintHandler(nil)
	defer SetCompletionHandler(nil)

	SetMaskMode(true)
	defer SetMaskMode(false)

	hint := callHintHook("secret")
	c.Assert(hint.isNil, Equals, true)

	completions := callCompletionHook("secret")
	c.Assert(completions.length, Equals, 0)
	c.Assert(completions.cvecNil, Equals, true)

	c.Assert(hintCalls, Equals, 0)
	c.Assert(completionCalls, Equals, 0)
}

func (s *LinenoiseSuite) TestHooksWithMaskModeDisabled(c *C) {
	SetMaskMode(false)

	SetHintHandler(func(input string) string { return "hint" })
	SetCompletionHandler(func(input string) []string { return []string{"first", "second"} })

	defer SetHintHandler(nil)
	defer SetCompletionHandler(nil)

	c.Assert(SetHintColor(90, false), IsNil)

	hint := callHintHook("input")
	c.Assert(hint.isNil, Equals, false)
	c.Assert(hint.text, Equals, "hint")
	c.Assert(hint.color, Equals, 90)
	c.Assert(hint.bold, Equals, 0)

	completions := callCompletionHook("input")
	c.Assert(completions.length, Equals, 2)
	c.Assert(completions.cvecNil, Equals, false)
	c.Assert(completions.values[0], Equals, "first")
	c.Assert(completions.values[1], Equals, "second")

	SetCompletionHandler(func(input string) []string { return nil })

	completions = callCompletionHook("input")
	c.Assert(completions.length, Equals, 0)
	c.Assert(completions.cvecNil, Equals, true)
}
