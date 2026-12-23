package distill

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var reviewNoise = []string{
	"<environment_context>", "<user_instructions>", "<permissions instructions>",
	"<system-reminder>", "<local-command-caveat>", "<local-command-stdout>", "<command-name>",
	"<task-notification>", "<agent-notification>", "[Compressed conversation section]",
}

// CleanInputText strips system/environment noise wrappers from a raw message text.
func CleanInputText(raw string) (string, bool) {
	cleaned, ok := cleanReviewInput(Input{ID: "x", Role: "user", Text: raw})
	if !ok {
		return "", false
	}
	return cleaned.Text, true
}

func cleanReviewInput(message Input) (Input, bool) {
	text := strings.TrimSpace(message.Text)
	if strings.HasPrefix(text, "# AGENTS.md instructions for ") {
		_, body, _ := strings.Cut(text, "\n")
		if strings.HasPrefix(strings.TrimSpace(body), "<INSTRUCTIONS>") {
			if _, remaining, found := strings.Cut(body, "</INSTRUCTIONS>"); found {
				text = strings.TrimSpace(remaining)
			}
		}
	}
	for _, prefix := range reviewNoise {
		if !strings.HasPrefix(text, prefix) {
			continue
		}
		end := strings.IndexByte(prefix, '>')
		if prefix[0] != '<' || end < 0 {
			return Input{}, false
		}
		if _, remaining, found := strings.Cut(text, "</"+prefix[1:end]+">"); found {
			text = strings.TrimSpace(remaining)
		}
	}
	if text == "" || message.ID == "" || (message.Role != "user" && message.Role != "assistant") {
		return Input{}, false
	}
	message.Text = text
	return message, true
}

func reviewInputAt(messages []Input, index int) (Input, bool) {
	msg, ok := cleanReviewInput(messages[index])
	if !ok || msg.Role != "user" || len(msg.Text) > 48 {
		return msg, ok
	}
	switch strings.TrimRight(strings.ToLower(msg.Text), ".!。！") {
	case "thanks", "thank you", "收到", "谢谢", "谢谢你", "感谢", "好的谢谢":
		return msg, false
	}
	if reviewApproval(msg) {
		proposal, _ := priorProposal(messages, index)
		return msg, proposal.ID != ""
	}
	return msg, true
}

func reviewApproval(msg Input) bool {
	if msg.Role != "user" || len(msg.Text) > 48 {
		return false
	}
	switch strings.TrimRight(strings.ToLower(msg.Text), ".!。！") {
	case "ok", "okay", "yes", "yep", "lgtm", "continue", "go on",
		"好的", "好", "嗯", "行", "可以", "没问题", "继续", "好的继续":
		return true
	}
	return false
}

func priorProposal(messages []Input, index int) (Input, int) {
	for i := index - 1; i >= 0; i-- {
		if prev, ok := cleanReviewInput(messages[i]); ok {
			if prev.Role == "assistant" && reviewProposal(prev.Text) {
				return prev, i
			}
			break
		}
	}
	return Input{}, -1
}

func reviewProposal(text string) bool {
	if strings.HasSuffix(text, "？") || strings.HasSuffix(text, "?") {
		return true
	}
	tail := strings.TrimRight(reviewTail(text, 420), "。！.!")
	last := tail
	if end := strings.LastIndexAny(tail, "\n。！？!?"); end >= 0 {
		_, size := utf8.DecodeRuneInString(tail[end:])
		last = tail[end+size:]
	}
	last = strings.ToLower(last)
	for _, cue := range []string{"建议", "是否", "要不要", "请确认", "如果你同意", "would you like", "please confirm"} {
		if strings.Contains(last, cue) {
			return true
		}
	}
	return false
}

func repeatedReviewProgress(msg Input, seen map[string]bool) bool {
	if msg.Role == "user" {
		clear(seen)
		return false
	}
	if msg.Role != "assistant" || len(msg.Text) > 240 || strings.ContainsAny(msg.Text, "\n?？") {
		return false
	}
	for _, prefix := range []string{"我先", "我会先", "我正在", "正在", "接下来我会", "I'll check", "I’ll check", "I'm checking"} {
		if strings.HasPrefix(msg.Text, prefix) && !reviewProposal(msg.Text) {
			repeated := seen[msg.Text]
			seen[msg.Text] = true
			return repeated
		}
	}
	return false
}

func reviewTail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return "…" + strings.ToValidUTF8(text[len(text)-limit+len("…"):], "")
}

// Some transcripts flatten a log into a single line of repeated sentences.
func foldReviewRepeats(text string) string {
	separator := "\n"
	if !strings.Contains(text, separator) {
		separator = "。"
	}
	var out strings.Builder
	var previous string
	offset, copied, repeatStart, repeats := 0, 0, 0, 0
	flush := func() {
		if repeats == 0 {
			return
		}
		marker := "[以上片段共 " + strconv.Itoa(repeats+1) + " 次]\n"
		if len(marker) < offset-repeatStart {
			out.WriteString(text[copied:repeatStart])
			out.WriteString(marker)
			copied = offset
		}
		repeats = 0
	}
	for part := range strings.SplitAfterSeq(text, separator) {
		if part == "" {
			break
		}
		content := strings.TrimSuffix(part, separator)
		if offset > 0 && previous == content {
			if repeats == 0 {
				repeatStart = offset
			}
			repeats++
		} else {
			flush()
		}
		offset += len(part)
		previous = content
	}
	flush()
	if copied == 0 {
		return text
	}
	out.WriteString(text[copied:])
	return out.String()
}

var (
	reviewError     = regexp.MustCompile(`(?i)异常|报错|错误|失败|panic:|\berror\b|\bfail(?:ed)?\b|exception\b`)
	reviewErrorCode = regexp.MustCompile(`\b(?:E(?:CONN|TIMED|HOST|ADDR|ACCES|PERM|NOENT|PIPE|INVAL|XIST|OF|NET|AI_)[A-Z_]*|[A-Z]{1,10}[-_]?[0-9]{3,}|HTTP [45][0-9]{2})\b`)
	reviewResult    = regexp.MustCompile(`(?i)验收结果|验证结果|测试结果|复测|测试通过|测试失败|\bPASS(?:ED)?\b|\bFAIL(?:ED)?\b|tests? (?:passed|failed)\b`)
)

func shortenReviewMessage(message Input, limit int) string {
	text := message.Text
	anchors := []int{0, len(text)}
	for _, marker := range []*regexp.Regexp{reviewError, reviewErrorCode} {
		if loc := marker.FindStringIndex(text); loc != nil {
			anchors = append(anchors, loc[0])
		}
	}
	lastResult := -1
	for offset := 0; offset < len(text); {
		loc := reviewResult.FindStringIndex(text[offset:])
		if loc == nil {
			break
		}
		lastResult = offset + loc[0]
		offset += loc[1]
	}
	if lastResult >= 0 {
		anchors = append(anchors, lastResult)
	}
	if len(anchors) == 2 {
		return shorten(message, limit)
	}
	slices.Sort(anchors)
	// Fit chronological source windows using the actual escaped JSON byte length.
	best := ""
	for low, high := 1, limit; low <= high; {
		radius := (low + high) / 2
		var excerpt strings.Builder
		end := 0
		for _, anchor := range anchors {
			left, right := max(anchor-radius, 0), min(anchor+radius, len(text))
			for left < right && !utf8.RuneStart(text[left]) {
				left++
			}
			for right < len(text) && !utf8.RuneStart(text[right]) {
				right++
			}
			if left > end {
				excerpt.WriteString("\n[…]\n")
			}
			if right > end {
				excerpt.WriteString(text[max(end, left):right])
				end = right
			}
		}
		message.Text = excerpt.String()
		raw, _ := json.Marshal(message)
		if len(raw) > limit {
			high = radius - 1
		} else {
			best = string(raw)
			low = radius + 1
		}
	}
	return best
}

// UserFeedbackQuote returns the attributed result as it is shown in reviews and reports.
func (topic Topic) UserFeedbackQuote() string {
	quote, ok := strings.CutPrefix(topic.Outcome, "用户反馈：")
	if !ok {
		return ""
	}
	return strings.TrimSpace(quote)
}

const failureWords = `(?:问题|错误|故障|异常)(?:仍然?|还|依然)在|还是不行|仍然?不行|还不行|还(是|会)报错|仍然?报错|(?:没|没有|未|不)通过|失败|丢失|(?:依然|还是|仍然)超时|still (?:fails?|broken)|\bfailed\b`
const successWords = `(?:没有|不再|没再|未再|没)(?:失败|丢失|报错)|通过|正常了|可以了|成功了|恢复了|解决了|修好了|(?:配置|设置|数据|记录|文件)还在|生效了|能用了|\b(?:passed|works now)\b`

var (
	feedbackIntent = regexp.MustCompile(`(?i)[?？]|^(请|是否|如果|希望|需要|麻烦|能否|能不能|帮我|想|打算|我想|我打算|我准备|我要|等我|待|please\b|if\b|can\b|could\b|will\b|I will\b)|了吗|了么|不确定|不知道|还没测|还没有测|待验证|尚未验证`)
	feedbackResult = regexp.MustCompile(`(?i)(` + failureWords + `)|(?:` + successWords + `)`)
	feedbackTest   = regexp.MustCompile(`(?i)测过|试过|重启后|我刚测|实测|亲测|复测(?:后|了|[，,：:])|\bI (?:re)?tested\b`)
)

// Match a complete source sentence so “没有通过” cannot be cited as “通过”.
func SupportsUserFeedback(text, quote string) bool {
	if quote == "" || feedbackIntent.MatchString(quote) ||
		!(feedbackResult.MatchString(quote) || feedbackTest.MatchString(quote)) {
		return false
	}
	want := strings.TrimRight(quote, ".。!！")
	for offset := 0; offset < len(text); {
		pos := strings.Index(text[offset:], want)
		if pos < 0 {
			break
		}
		start := offset + pos
		offset = start + len(want)
		before := strings.TrimRight(text[:start], " \t")
		after := strings.TrimLeft(text[offset:], " \t")
		left, _ := utf8.DecodeLastRuneInString(before)
		right, _ := utf8.DecodeRuneInString(after)
		if (before == "" || strings.ContainsRune("。！？.!?\r\n", left)) &&
			(after == "" || strings.ContainsRune("。！.!\r\n", right)) {
			return true
		}
	}
	return false
}

func successfulUserFeedback(quote string) bool {
	// The last result can supersede an earlier failure in the same sentence.
	results := feedbackResult.FindAllStringSubmatchIndex(quote, -1)
	return len(results) > 0 && results[len(results)-1][2] < 0
}
