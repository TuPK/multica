package zalo

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// A person answers a job notice by typing a keyword and the notice's short number
// (phase 3 spec 5.4): "XONG 3" closes job #3, "SỬA 3 thêm giá" asks for a change.
// ParseReply only reads the text. Whether a number names a job, and whether the
// person may act on it, is decided by the service that applies the reply.

// Reply verbs.
const (
	ReplyDone   = "done"
	ReplyRevise = "revise"
)

// Reply is one parsed answer to a job notice.
type Reply struct {
	// Verb is ReplyDone or ReplyRevise.
	Verb string
	// Ref is the notice's short number, or 0 when the message gave none.
	Ref int
	// Note is the change asked for. It is only read for ReplyRevise.
	Note string
}

// maxReplyRef keeps the number inside the int32 column it is matched against.
const maxReplyRef = 1<<31 - 1

// ParseReply reads a message as an answer to a job notice. The keyword ("xong" or
// "sửa", with or without marks, in any case) must be the first word: "tôi xong
// rồi" is not an answer and goes on to the conversation. Without a number, the
// rest of a "xong" message is ignored and the number is 0, so the service decides
// which job it means. A number of 0 or one too large to be a notice's is not a
// number: the message is not taken as an answer.
func ParseReply(text string) (Reply, bool) {
	text = strings.TrimSpace(text)
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}
	var verb string
	switch foldWord(trimTrailingPunct(text[:end])) {
	case "xong":
		verb = ReplyDone
	case "sua":
		verb = ReplyRevise
	default:
		return Reply{}, false
	}
	rest := strings.TrimSpace(text[end:])

	ref := 0
	if digits, after, ok := leadingRef(rest); ok {
		n, err := strconv.Atoi(digits)
		if err != nil || n < 1 || n > maxReplyRef {
			return Reply{}, false
		}
		ref, rest = n, after
	}

	r := Reply{Verb: verb, Ref: ref}
	if verb == ReplyRevise && !onlyPunct(rest) {
		r.Note = strings.TrimSpace(rest)
	}
	return r, true
}

// leadingRef splits a number off the front of s: digits, optionally after "#" (the
// way a notice prints it). The number must end at a space, punctuation or the end
// of the text, so "3a" is not a number.
func leadingRef(s string) (digits, rest string, ok bool) {
	body := strings.TrimPrefix(s, "#")
	i := 0
	for i < len(body) && body[i] >= '0' && body[i] <= '9' {
		i++
	}
	if i == 0 {
		return "", s, false
	}
	if i < len(body) {
		next, _ := utf8.DecodeRuneInString(body[i:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) {
			return "", s, false
		}
	}
	return body[:i], strings.TrimSpace(body[i:]), true
}

// trimTrailingPunct drops punctuation and spaces from the end of a word.
func trimTrailingPunct(s string) string {
	return strings.TrimRightFunc(s, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
}

func onlyPunct(s string) bool {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) }) == ""
}

// foldWord lowercases a word and removes its marks, so "SỬA", "sửa" and "sua"
// compare equal. "đ" has no decomposition and is mapped by hand.
func foldWord(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		r = unicode.ToLower(r)
		if r == 'đ' {
			r = 'd'
		}
		b.WriteRune(r)
	}
	return b.String()
}
