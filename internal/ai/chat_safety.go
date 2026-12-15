/*
Purpose: Block recognizable sensitive text.
Used by: KubeSift Ask AI.
Responsibilities: Hold unverified response fragments until they are safe to publish.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxReply = 32 << 10

var unsafeText = errors.New("Possible sensitive data blocked. Replace credentials and Secret values with placeholders.")
var replyLimit = errors.New("Reply exceeded 32 KiB. Ask for a shorter answer.")
var credentialPattern = regexp.MustCompile(`(?i)(-----BEGIN[ A-Z0-9_-]*PRIVATE|\bbearer[ \t]+[^\s]+|\b(sk-|gh[pousr]_|github_pat_|AKIA|eyJ[a-z0-9_-]+\.)[a-zA-Z0-9_-]+|(?:\b|_)(token|password|passwd|api[-_ ]?key|access[-_]?token|auth-provider|client-(key|certificate)(-data)?|id-token|refresh-token|tokenFile|authorization|x-api-key|aws_secret_access_key|client_secret)["']?\s*[:=]|\bstringData["']?\s*:)`)
var unsafeTail = regexp.MustCompile(`(?i)(-----BEGIN[ A-Z0-9_-]*|\bbearer\s*|\bsk-)\z`)
var secretKind = regexp.MustCompile(`(?i)\bkind["']?\s*:\s*["']?secret\b`)
var dataField = regexp.MustCompile(`(?i)\bdata["']?\s*:`)

func checkText(s string) error {
	if len(s) > maxRequest {
		return errors.New("Shorten the question to fit the 64 KiB request limit.")
	}
	if !utf8.ValidString(s) || credentialPattern.MatchString(s) || secretKind.MatchString(s) && dataField.MatchString(s) {
		return unsafeText
	}
	return nil
}

type outputGate struct {
	text              strings.Builder
	released, checked int
	key               string
	blocked           bool
}

// A truncated credential can end before a newline or a closing Markdown fence.
// Only examine text that is about to become visible, including the final tail.
func (g *outputGate) ambiguous(s string) bool {
	if len(g.key) < 6 {
		return false
	}
	for _, word := range strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '`' }) {
		for i := strings.Index(word, g.key[:6]); i >= 0; i = strings.Index(word, g.key[:6]) {
			word = word[i:]
			if strings.HasPrefix(g.key, word) {
				return true
			}
			word = word[1:]
		}
	}
	return false
}
func (g *outputGate) push(chunk string, final bool) (string, error) {
	if g.blocked {
		return "", unsafeText
	}
	if g.text.Len()+len(chunk) > maxReply {
		return "", replyLimit
	}
	g.text.WriteString(chunk)
	s := g.text.String()
	if !final && len(s)-g.checked < 32 {
		return "", nil
	}
	g.checked = len(s)
	if final && unsafeTail.MatchString(s) || checkText(s) != nil || g.key != "" && strings.Contains(s, g.key) {
		g.blocked = true
		return "", unsafeText
	}
	end := len(s)
	if !final {
		end = strings.LastIndexAny(s, " \t\n") + 1
		// Keep potential multiword markers until the following text is known.
		if i := strings.LastIndex(s, "-----BEGIN"); i >= g.released {
			end = i
		}
		if i := strings.LastIndex(s[:end], "Bearer"); i >= g.released {
			end = i
		}
		for end > g.released && !utf8.ValidString(s[:end]) {
			end--
		}
		if dataField.MatchString(s) {
			return "", nil
		}
		if end <= g.released {
			return "", nil
		}
	}
	out := s[g.released:end]
	if g.ambiguous(out) {
		g.blocked = true
		return "", unsafeText
	}
	g.released = end
	return out, nil
}
