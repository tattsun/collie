package session

import (
	"strings"
	"unicode/utf8"
)

// Tool results go to the calling agent's model, and its MCP client
// refuses long ones: Claude Code takes at most 25,000 tokens from a tool
// by default (MAX_MCP_OUTPUT_TOKENS) and puts a longer result in a file
// instead. What counts is tokens, not characters: English prose runs
// about 4 characters a token, code and diffs 2 to 3, Japanese about 1.
// Collie can't count tokens the model's way, so it estimates them, erring
// high, and keeps read_session's and read_diff's answers within
// maxToolTokens.
const maxToolTokens = 20000

// tokenCount estimates the tokens of a text, a rune at a time, set to
// come out a little high (checked against a Go diff Claude Code refused:
// over 25,000 tokens in 60,339 characters):
//   - a run of ASCII letters: 1, plus 1 for every 4 letters after the
//     first (identifiers split into several);
//   - a run with digits in it (numbers, hashes): 1 for every 2 characters;
//   - a space: none (it goes with what follows); other whitespace (line
//     breaks, indentation): 1 a run, plus 1 for every 8 characters;
//   - any other ASCII character (punctuation, operators): 1;
//   - any other character: 1.25 (Japanese, accents, dashes), 2 outside
//     the Basic Multilingual Plane (emoji).
//
// That makes about 2.2 characters a token for a Go diff, 3 for English
// prose and 1 for Japanese. It counts in quarter tokens.
type tokenCount struct {
	q           int  // quarter tokens
	word, digit int  // the run of letters and digits under way, and its digits
	space       int  // the run of whitespace under way
	breaks      bool // it has more than a space
}

func (c *tokenCount) add(r rune) {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		c.endSpace()
		c.word++
		return
	case r >= '0' && r <= '9':
		c.endSpace()
		c.word++
		c.digit++
		return
	}
	c.endWord()
	if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
		c.space++
		if c.space > 1 || r != ' ' {
			c.breaks = true
		}
		return
	}
	c.endSpace()
	switch {
	case r < 0x80:
		c.q += 4
	case r < 0x10000:
		c.q += 5
	default:
		c.q += 8
	}
}

func (c *tokenCount) wordCost() int {
	switch {
	case c.word == 0:
		return 0
	case c.digit > 0:
		return 4 * ((c.word + 1) / 2)
	}
	return 4 * (1 + (c.word-1)/4)
}

func (c *tokenCount) spaceCost() int {
	if !c.breaks {
		return 0
	}
	return 4 * (1 + c.space/8)
}

func (c *tokenCount) endWord() {
	c.q += c.wordCost()
	c.word, c.digit = 0, 0
}

func (c *tokenCount) endSpace() {
	c.q += c.spaceCost()
	c.space, c.breaks = 0, false
}

// total is the estimate so far, in tokens; it never goes down as runes
// are added.
func (c *tokenCount) total() int { return (c.q + c.wordCost() + c.spaceCost() + 3) / 4 }

// estTokens estimates how many tokens s takes (see tokenCount).
func estTokens(s string) int {
	var c tokenCount
	for _, r := range s {
		c.add(r)
	}
	return c.total()
}

// cutTokens shortens s to about n tokens: the longest start of s that
// fits, cut at a line end in its last quarter if there is one, and never
// inside a character.
func cutTokens(s string, n int) string {
	var c tokenCount
	for i, r := range s {
		c.add(r)
		if c.total() <= n {
			continue
		}
		if j := strings.LastIndexByte(s[:i], '\n'); j >= i*3/4 && j >= 0 {
			return s[:j+1]
		}
		return s[:i]
	}
	return s
}

// runes counts the characters of s.
func runes(s string) int { return utf8.RuneCountInString(s) }
