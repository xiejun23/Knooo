package distill

import (
	"regexp"
	"strings"
)

var observerPrivate = regexp.MustCompile(`(?i)</?private\b[^<>\r\n]*>?|-----(?:BEGIN|END) [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)

// TranscriptPrivacy tracks private spans across turns and persisted checkpoints.
type TranscriptPrivacy struct{ private, key int }

// Skip checks one message in transcript order and hides both span boundaries.
func (p *TranscriptPrivacy) Skip(text string) bool {
	hidden := p.private > 0 || p.key > 0
	if !strings.Contains(text, "<") && !strings.Contains(text, "-----") {
		return hidden
	}
	for _, tag := range observerPrivate.FindAllString(text, -1) {
		hidden = true
		switch {
		case strings.HasPrefix(tag, "</"):
			p.private = max(0, p.private-1)
		case strings.HasPrefix(tag, "<"):
			if !strings.HasSuffix(tag, "/>") {
				p.private++
			}
		case strings.EqualFold(tag[:8], "-----END"):
			p.key = max(0, p.key-1)
		default:
			p.key++
		}
	}
	return hidden
}

var secretRedactionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\bsk-(?:proj-|ant-|or-v1-)?[A-Za-z0-9_-]{16,}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{16,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/?#@]+@`),
	regexp.MustCompile(`(?i)\bauthorization\s*:\s*(?:bearer|basic)\s+[^\s,;]+`),
	regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{16,}`),
	regexp.MustCompile(`(?i)\b(api[_-]?key|(?:access[_-]?|refresh[_-]?)?token|secret[_-]?key|client[_-]?secret|password|passwd)["'\x60]?\s*[:=]\s*(?:"(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*'|\x60[^\x60\r\n]*\x60|[^\s,;]+)`),
}

// RedactSecrets masks credential-like literals before memory entries leave Knooo to another agent.
func RedactSecrets(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	out := text
	for i, pattern := range secretRedactionPatterns {
		if i == len(secretRedactionPatterns)-1 {
			out = pattern.ReplaceAllString(out, "$1=[REDACTED]")
			continue
		}
		out = pattern.ReplaceAllString(out, "[REDACTED]")
	}
	return out
}
