package sdlcaudit

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// NotifyConfig says where the one message of an audit goes.
type NotifyConfig struct {
	Token   string
	ChatID  string
	BaseURL string        // empty: the Telegram API
	Pause   time.Duration // before the second and, doubled, the third attempt; 0 means 2 s
}

// Message holds numbers and a link only. It never quotes code or documents, because the
// chat is outside the audited project's control.
type Message struct {
	Product     string
	Version     string
	Verdict     string
	Provisional bool
	Pass        int
	Fail        int
	Open        int
	Findings    int
	Critical    int
	High        int
	Link        string
}

type NotifyResult struct {
	Status   string `json:"status"` // "sent", "skipped" or "failed"
	Reason   string `json:"reason,omitempty"`
	Attempts int    `json:"attempts"`
}

func (m Message) text() string {
	verdict := cmp.Or(verdictLabels[m.Verdict], m.Verdict)
	if m.Provisional {
		verdict += " (tạm tính)"
	}
	out := fmt.Sprintf("Kiểm định %s\nKết luận: %s\nHạng mục: %d đạt, %d không đạt, %d chưa đủ căn cứ\nPhát hiện: %d (nghiêm trọng %d, cao %d)",
		strings.TrimSpace(m.Product+" "+m.Version), verdict, m.Pass, m.Fail, m.Open, m.Findings, m.Critical, m.High)
	if m.Link != "" {
		out += "\n" + m.Link
	}
	return out
}

// Notify sends the message, trying up to three times. A failure never stops an audit, so
// it is a result and not an error.
func Notify(ctx context.Context, c NotifyConfig, m Message) NotifyResult {
	if c.Token == "" || c.ChatID == "" {
		return NotifyResult{Status: "skipped", Reason: "no chat or no token is configured"}
	}
	body, _ := json.Marshal(map[string]any{"chat_id": c.ChatID, "text": m.text(), "disable_web_page_preview": true})
	res := NotifyResult{Status: "failed"}
	client := &http.Client{Timeout: 20 * time.Second}
	pause := cmp.Or(c.Pause, 2*time.Second)
	for res.Attempts < 3 {
		if res.Attempts > 0 {
			select {
			case <-ctx.Done():
				return res
			case <-time.After(pause):
			}
			pause *= 2
		}
		res.Attempts++
		status, err := c.post(ctx, client, body)
		switch {
		case err != nil:
			res.Reason = strings.ReplaceAll(err.Error(), c.Token, "***") // the URL in the error holds the token
		case status == http.StatusOK:
			return NotifyResult{Status: "sent", Attempts: res.Attempts}
		default:
			res.Reason = fmt.Sprintf("the chat service answered %d", status)
			if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
				return res
			}
		}
	}
	return res
}

func (c NotifyConfig) post(ctx context.Context, client *http.Client, body []byte) (int, error) {
	url := cmp.Or(c.BaseURL, "https://api.telegram.org") + "/bot" + c.Token + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, nil
}

const notifyFile = "notify.json"

// NotifyOnce sends the outcome of the audit unless it was already sent.
func (r *Run) NotifyOnce(ctx context.Context, c NotifyConfig, link string) (NotifyResult, error) {
	var done NotifyResult
	if err := readJSON(r.path(notifyFile), &done); err == nil && done.Status == "sent" {
		return NotifyResult{Status: "skipped", Reason: "this audit was already announced"}, nil
	}
	var score ScoreReport
	if err := readJSON(r.path("score.json"), &score); err != nil {
		return done, fmt.Errorf("run `delegora audit score` first: %w", err)
	}
	d, err := r.reportData(score, ReportText{})
	if err != nil {
		return done, err
	}
	n := d.counts()
	at := func(k string) int { v, _ := n[k].(int); return v }
	res := Notify(ctx, c, Message{Product: r.State.Profile.Product.Name, Version: r.State.TargetVersion, Verdict: score.Verdict, Provisional: score.Provisional,
		Pass: at("items_pass"), Fail: at("items_fail"), Open: at("items_open"), Findings: at("findings"), Critical: at("critical"), High: at("high"), Link: link})
	return res, writeJSON(r.path(notifyFile), res)
}
