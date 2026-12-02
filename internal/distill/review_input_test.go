package distill

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReviewSendsDecisionsAndLogEvidence(t *testing.T) {
	const progress = "我先看一下相关文件。"
	const proposal = "是否按方案二保留旧配置？"
	const result = "验收结果：重启后配置丢失。"
	filler := strings.Repeat("普通日志行。", 300)
	messages := []Input{
		{"u1", "user", "排查设置能否在重启后保留。"},
		{"a1", "assistant", progress}, {"a2", "assistant", progress}, {"a3", "assistant", progress},
		{"a4", "assistant", proposal}, {"u2", "user", "可以。"},
		{"a5", "assistant", filler + "首次异常 E203。" + filler + result + filler},
		{"a6", "assistant", progress}, {"u3", "user", "谢谢。"}, {"a7", "assistant", progress},
	}
	for _, tc := range []struct {
		start, budget int
		ids           []string
	}{
		{0, DefaultInputBudget, []string{"u1", "a1", "a4", "u2", "a5", "a6", "a7"}},
		{2, DefaultInputBudget, []string{"u1", "a4", "u2", "a5", "a6", "a7"}},
		{0, MinInputBudget, []string{"u1", "a1", "a4", "a4", "u2", "a5", "a6", "a7"}},
		{5, MinInputBudget, []string{"a4", "u2", "a5", "a6", "a7"}},
	} {
		t.Run(fmt.Sprintf("start_%d_budget_%d", tc.start, tc.budget), func(t *testing.T) {
			var received []string
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Messages []struct{ Content string } }
				var batch []Input
				if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 ||
					json.Unmarshal([]byte(req.Messages[1].Content), &batch) != nil {
					t.Error("invalid payload")
					http.Error(w, "invalid", http.StatusBadRequest)
					return
				}
				if len(req.Messages[0].Content)+len(req.Messages[1].Content)+128 > tc.budget {
					t.Error("request exceeds its input budget")
				}
				for _, msg := range batch {
					received = append(received, msg.ID)
					if msg.ID == "a5" && (!strings.Contains(msg.Text, "E203") || !strings.Contains(msg.Text, result) ||
						len(msg.Text) >= len(filler) || !utf8.ValidString(msg.Text)) {
						t.Errorf("failed to compact log and preserve evidence (bytes=%d)", len(msg.Text))
					}
				}
				reply := `{"topics":[]}`
				if tc.start == 5 {
					reply = `{"topics":[{"title":"配置持久化","problem":"确认旧配置的处理","approach":"选定保留旧配置的方案","status":"open","evidence":["a4","u2"]}]}`
				}
				fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
			}))
			defer gateway.Close()
			config := Config{Provider: "gateway", Model: "test", BaseURL: gateway.URL, InputBudget: tc.budget}
			if tc.budget == MinInputBudget {
				config.OutputBudget = MinOutputBudget
			}
			cursor := tc.start
			err := Review(context.Background(), config, Model{}, messages, tc.start, nil, func(next int, topics []Topic) error {
				cursor = next
				if tc.start == 5 && (len(topics) != 1 || !slices.Equal(topics[0].Evidence, []string{"a4", "u2"})) {
					t.Fatalf("decision should cite the original proposal and approval: %+v", topics)
				}
				return nil
			})
			if err != nil || cursor != len(messages) || !slices.Equal(received, tc.ids) {
				t.Fatalf("messages=%v, cursor=%d, err=%v", received, cursor, err)
			}
		})
	}
}

func TestReviewAcceptsGroundedUserFeedback(t *testing.T) {
	for _, tc := range []struct {
		source, quote, status string
		ok                    bool
	}{
		{"我重启测过了，配置还在。", "我重启测过了，配置还在。", "verified", true},
		{"还是不行。", "还是不行。", "open", true},
		{"v0.1.5 复测通过。", "v0.1.5 复测通过。", "verified", true},
		{"之前失败，现在复测通过了。", "之前失败，现在复测通过了。", "verified", true},
		{"重启后配置没有丢失。", "重启后配置没有丢失。", "verified", true},
		{"复测通过？", "复测通过。", "verified", false},
		{"还没测过。", "还没测过。", "verified", false},
		{"还是不行。", "还是不行。", "resolved", false},
		{"我测过了。", "我测过了。", "verified", false},
		{"重启后问题还在。", "重启后问题还在。", "resolved", false},
		{"复测没有通过。", "通过。", "verified", false},
		{"请确认重启后配置还在。", "请确认重启后配置还在。", "verified", false},
		{"复测通过了吗？", "复测通过了吗？", "verified", false},
		{"可以。", "可以。", "verified", false},
	} {
		topic := Topic{Title: "重启配置", Problem: "确认配置持久化", Outcome: "用户反馈：" + tc.quote, Status: tc.status, Evidence: []string{"u"}}
		source := []Input{{"u", "user", tc.source}}
		if err := validateReviewTopic(topic, source); (err == nil) != tc.ok {
			t.Errorf("source %q / outcome %q / %s: %v", tc.source, tc.quote, tc.status, err)
		}
		if tc.ok {
			topic.Approach = "修改持久化逻辑"
			if validateReviewTopic(topic, source) == nil {
				t.Error("user feedback accepted as evidence of an implementation")
			}
		}
	}
}

func TestReviewShortRepliesFollowTheProposal(t *testing.T) {
	for _, tc := range []struct {
		prior, reply string
		keep         bool
	}{
		{"建议保留旧配置。", "好。", true},
		{"是否保留旧配置？", "谢谢。", false},
		{"配置修改完成。", "可以。", false},
		{"配置修改完成。", "可以？", true},
		{"配置修改完成。", "还是不行。", true},
	} {
		messages := []Input{{"a", "assistant", tc.prior}, {"tool", "tool", "tool stdout"}, {"u", "user", tc.reply}}
		if _, ok := reviewInputAt(messages, 2); ok != tc.keep {
			t.Errorf("%q followed by %q: kept=%v", tc.prior, tc.reply, ok)
		}
	}
}

func TestReviewExcerptsFitEscapedByteBudget(t *testing.T) {
	var log strings.Builder
	for i := range 200 {
		switch i {
		case 35:
			log.WriteString("首次异常：写入失败\n")
		case 77:
			log.WriteString("错误码 ECONNREFUSED\n")
		case 142:
			log.WriteString("最终测试结果：超时\n")
		default:
			fmt.Fprintf(&log, "步骤 %d <read> \"配置\"\n", i)
		}
	}
	msg := Input{"log", "assistant", log.String()}
	const budget = 630
	raw := shortenReviewMessage(msg, budget)
	var excerpt Input
	if len(raw) > budget || json.Unmarshal([]byte(raw), &excerpt) != nil || excerpt.ID != msg.ID ||
		strings.ContainsRune(excerpt.Text, '�') {
		t.Fatalf("invalid excerpt (%d bytes): %s", len(raw), raw)
	}
	last := -1
	for _, anchor := range []string{"步骤 0", "首次异常：写入失败", "ECONNREFUSED", "最终测试结果：超时", "步骤 199"} {
		i := strings.Index(excerpt.Text, anchor)
		if i <= last {
			t.Fatalf("missing or out-of-order %q in %s", anchor, excerpt.Text)
		}
		last = i
	}
	lines := "起始\n" + strings.Repeat("waiting\n", 100) + "结果\n" + strings.Repeat("done\n", 50) + "done"
	folded := foldReviewRepeats(lines)
	if folded != "起始\nwaiting\n[以上片段共 100 次]\n结果\ndone\n[以上片段共 51 次]\n" {
		t.Fatalf("unexpected log counts: %q", folded)
	}
}

func TestReviewFoldsUnderBudgetAndValidatesOriginalEvidence(t *testing.T) {
	const repeated = "正在检查：复测失败。\n"
	const result = "我重启复测后，配置还是丢失。"
	const sentence = "等待配置服务响应。"
	smallRuns := strings.Repeat("x\nx\ny\ny\n", 20)
	messages := []Input{
		{"u1", "user", smallRuns + strings.Repeat(repeated, 30) + result + "\n" + smallRuns + "结束"},
		{"a1", "assistant", strings.Repeat(sentence, 20) + "已记录。"},
	}
	original := slices.Clone(messages)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var req struct{ Messages []struct{ Content string } }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		reply := fmt.Sprintf(`{"topics":[{"title":"配置复测","problem":"核对配置持久化","status":"open","outcome":"用户反馈：%s","evidence":["u1"]}]}`, result)
		if requests == 1 {
			var batch []Input
			if json.Unmarshal([]byte(req.Messages[1].Content), &batch) != nil || len(batch) != 2 {
				http.Error(w, "invalid transcript", http.StatusBadRequest)
				return
			}
			want := []Input{
				{"u1", "user", smallRuns + repeated + "[以上片段共 30 次]\n" + result + "\n" + smallRuns + "结束"},
				{"a1", "assistant", sentence + "[以上片段共 20 次]\n已记录。"},
			}
			if !slices.Equal(batch, want) {
				t.Errorf("outgoing transcript has %d duplicate log lines and %d repeated sentences, or changed surrounding evidence", strings.Count(batch[0].Text, repeated), strings.Count(batch[1].Text, sentence))
			}
			// This complete sentence exists only in the outgoing, annotated transcript.
			reply = strings.Replace(reply, result, `正在检查：复测失败。\n[以上片段共 30 次]`, 1)
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
	}))
	defer server.Close()
	checkpoints := 0
	err := Review(context.Background(), Config{Provider: "gateway", Model: "test", BaseURL: server.URL}, Model{}, messages, 0, nil, func(next int, topics []Topic) error {
		checkpoints++
		if next != len(messages) || len(topics) != 1 || topics[0].UserFeedbackQuote() != result {
			t.Errorf("invalid checkpoint after fabricated feedback: %d %+v", next, topics)
		}
		return nil
	})
	if err != nil || requests != 2 || checkpoints != 1 || !slices.Equal(messages, original) {
		t.Fatalf("requests=%d checkpoints=%d source changed=%t error=%v", requests, checkpoints, !slices.Equal(messages, original), err)
	}
}
