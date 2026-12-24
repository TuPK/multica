package sdlcaudit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNotifySendsNoQuotesAndRetriesThreeTimes(t *testing.T) {
	calls, body, fail := 0, "", 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		raw, _ := io.ReadAll(req.Body)
		body = string(raw)
		if calls <= fail {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	r := reportRun(t)
	if _, err := r.Score(); err != nil {
		t.Fatal(err)
	}
	c := NotifyConfig{Token: "123:abc", ChatID: "9", BaseURL: srv.URL, Pause: time.Millisecond}
	res, err := r.NotifyOnce(context.Background(), c, "https://app.example.com/i/DEMO-1")
	if err != nil || res.Status != "sent" || calls != 3 || res.Attempts != 3 {
		t.Fatalf("%+v %v after %d calls", res, err, calls)
	}
	if !strings.Contains(body, "KHÔNG ĐẠT") || !strings.Contains(body, "DEMO-1") || strings.Contains(body, "app.get") || strings.Contains(body, "script") {
		t.Error(body)
	}
	if res, _ = r.NotifyOnce(context.Background(), c, ""); res.Status != "skipped" || calls != 3 {
		t.Errorf("announced twice: %+v", res)
	}
	calls, fail = 0, 9
	if res := Notify(context.Background(), c, Message{}); res.Status != "failed" || calls != 3 {
		t.Errorf("%+v after %d calls", res, calls)
	}
	srv.Close()
	if res := Notify(context.Background(), c, Message{}); res.Status != "failed" || strings.Contains(res.Reason, "123:abc") {
		t.Errorf("%+v", res)
	}
}

func TestNotifyWithoutConfigIsSkipped(t *testing.T) {
	for _, c := range []NotifyConfig{{}, {Token: "x"}, {ChatID: "x"}} {
		if res := Notify(context.Background(), c, Message{}); res.Status != "skipped" || res.Attempts != 0 {
			t.Errorf("%+v", res)
		}
	}
}
