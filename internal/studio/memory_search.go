package studio

import (
	"regexp"
	"strings"
	"unicode"
)

// tokenizeSearchText normalizes English identifiers (splitting camelCase/snake_case)
// and expands CJK runs into overlapping bigrams so SQLite FTS5 unicode61 hits both languages reliably.
func tokenizeSearchText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	var tokens []string
	var asciiBuf strings.Builder
	var hanRun []rune

	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		raw := asciiBuf.String()
		asciiBuf.Reset()
		lower := strings.ToLower(raw)
		tokens = append(tokens, lower)
		parts := splitIdentifierParts(raw)
		if len(parts) > 1 {
			for _, part := range parts {
				if part != "" && part != lower {
					tokens = append(tokens, part)
				}
			}
		}
	}

	flushHan := func() {
		if len(hanRun) == 0 {
			return
		}
		if len(hanRun) == 1 {
			tokens = append(tokens, string(hanRun))
		} else {
			tokens = append(tokens, string(hanRun))
			for i := 0; i+1 < len(hanRun); i++ {
				tokens = append(tokens, string(hanRun[i:i+2]))
			}
		}
		hanRun = hanRun[:0]
	}

	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			hanRun = append(hanRun, r)
		case isASCIIWordRune(r):
			flushHan()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushHan()
		}
	}
	flushASCII()
	flushHan()
	return strings.Join(tokens, " ")
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func splitIdentifierParts(word string) []string {
	var parts []string
	var current strings.Builder
	runes := []rune(word)
	for i, r := range runes {
		if i > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			boundary := (unicode.IsLower(prev) && unicode.IsUpper(r)) ||
				(unicode.IsLetter(prev) && unicode.IsDigit(r)) ||
				(unicode.IsDigit(prev) && unicode.IsLetter(r)) ||
				(unicode.IsUpper(prev) && unicode.IsUpper(r) && nextLower)
			if boundary && current.Len() > 0 {
				parts = append(parts, strings.ToLower(current.String()))
				current.Reset()
			}
		}
		current.WriteRune(r)
	}
	if current.Len() > 0 {
		parts = append(parts, strings.ToLower(current.String()))
	}
	return parts
}

var devSynonymGroups = [][]string{
	{"tray", "托盘", "通知区域"},
	{"review", "回顾", "工作回顾"},
	{"knowledge", "知识", "知识库"},
	{"search", "搜索", "检索", "查找"},
	{"cache", "缓存"},
	{"auth", "鉴权", "认证", "授权", "密钥", "token"},
	{"window", "窗口", "webview"},
	{"report", "报告", "日报", "周报", "月报"},
	{"retry", "重试", "退避"},
	{"concurrency", "concurrent", "并发"},
	{"dedup", "deduplicate", "idempotent", "幂等", "去重"},
	{"startup", "autostart", "自启", "开机"},
	{"backup", "restore", "备份", "恢复"},
	{"timeout", "超时"},
	{"archive", "归档"},
	{"index", "索引"},
	{"sqlite", "数据库"},
	{"wsl", "linux"},
}

var devSynonymLookup = buildSynonymLookup()

func buildSynonymLookup() map[string][]string {
	m := make(map[string][]string)
	for _, group := range devSynonymGroups {
		for _, term := range group {
			key := strings.ToLower(term)
			for _, peer := range group {
				p := strings.ToLower(peer)
				if p != key {
					m[key] = append(m[key], p)
				}
			}
		}
	}
	return m
}

var memoryQuestionPhrases = regexp.MustCompile(
	`^(?:(?:请问|我想知道|(?:请|你?能|你?可以)?帮我(?:查找|查|找|看)(?:一下|下)?|(?:之前|上次|当时)的?|我们|这个|那个)\s*)+` +
		`|(?:(?:的|这个)?问题)?是?(?:怎么|如何)(?:处理|解决|实现|做|排查)?(?:的|了)?` +
		`|(?:的|了)?(?:呢|吗|呀)[？?]?$|(?:的|了)?[？?]$`)
var memoryQueryWords = regexp.MustCompile(`[a-zA-Z0-9]+|[\p{Han}]+`)

func buildMemoryFTSQuery(keywords string) string {
	var clauses []string
	for _, word := range memoryQueryWords.FindAllString(keywords, -1) {
		terms := splitIdentifierParts(word)
		if key := strings.ToLower(word); len(devSynonymLookup[key]) > 0 {
			terms = []string{key} // Preserve aliases such as SQLite and WebView.
		}
		for _, term := range terms {
			options := []string{memoryFTSPhrase(term)}
			for _, synonym := range devSynonymLookup[term] {
				options = append(options, memoryFTSPhrase(synonym))
			}
			clauses = append(clauses, "("+strings.Join(options, " OR ")+")")
		}
	}
	return strings.Join(clauses, " AND ")
}

// The index stores a Chinese run followed by its overlapping pairs. Keep the pairs
// adjacent so the synonym 通知区域 does not match 通知模板.
func memoryFTSPhrase(term string) string {
	tokens := strings.Fields(tokenizeSearchText(term))
	if len(tokens) > 1 {
		return quoteFTSTerm(strings.Join(tokens[1:], " "))
	}
	return quoteFTSTerm(term)
}

func quoteFTSTerm(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}
