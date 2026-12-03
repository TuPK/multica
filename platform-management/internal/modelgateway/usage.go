package modelgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// Usage is one metered call, ready to add to the day's row of its node. It has
// counts and a cost only; nothing of the request or response.
type Usage struct {
	WorkspaceID, NodeID string
	Day                 time.Time
	Input, Output       int64
	CacheRead           int64
	CacheWrite          int64
	CostMicroUSD        int64
}

// Store reads the spent totals and adds usage. The gateway checks the caps and
// then writes the usage in separate steps, so two calls in flight can pass the
// check together and overshoot a cap by the cost of one call each.
type Store interface {
	// WorkspaceMonthMicroUSD is the workspace's cost in the UTC month of at.
	WorkspaceMonthMicroUSD(ctx context.Context, workspaceID string, at time.Time) (int64, error)
	// GlobalDayMicroUSD is the cost of all workspaces on the UTC day of at.
	GlobalDayMicroUSD(ctx context.Context, at time.Time) (int64, error)
	AddUsage(ctx context.Context, u Usage) error
}

// PgStore keeps usage in platform_model_usage.
type PgStore struct{ q *db.Queries }

// NewPgStore returns a Store over a pool, connection or transaction.
func NewPgStore(pool db.DBTX) *PgStore { return &PgStore{q: db.New(pool)} }

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: dayOf(t), Valid: true} }

func uuidOf(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, fmt.Errorf("modelgateway: invalid uuid")
	}
	return u, nil
}

// WorkspaceMonthMicroUSD implements Store.
func (s *PgStore) WorkspaceMonthMicroUSD(ctx context.Context, workspaceID string, at time.Time) (int64, error) {
	ws, err := uuidOf(workspaceID)
	if err != nil {
		return 0, err
	}
	from, to := monthRange(at)
	return s.q.SumPlatformModelUsageForWorkspace(ctx, db.SumPlatformModelUsageForWorkspaceParams{
		WorkspaceID: ws, UsageDay: date(from), UsageDay_2: date(to),
	})
}

// GlobalDayMicroUSD implements Store.
func (s *PgStore) GlobalDayMicroUSD(ctx context.Context, at time.Time) (int64, error) {
	return s.q.SumPlatformModelUsageForDay(ctx, date(at))
}

// WorkspaceMonthsMicroUSD is the cost of every workspace in the UTC month of at,
// keyed by workspace id. A workspace with no usage is not in the map.
func (s *PgStore) WorkspaceMonthsMicroUSD(ctx context.Context, at time.Time) (map[string]int64, error) {
	from, to := monthRange(at)
	rows, err := s.q.SumPlatformModelUsageByWorkspace(ctx, db.SumPlatformModelUsageByWorkspaceParams{UsageDay: date(from), UsageDay_2: date(to)})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[uuidString(r.WorkspaceID)] = r.CostMicroUsd
	}
	return out, nil
}

// AddUsage implements Store.
func (s *PgStore) AddUsage(ctx context.Context, u Usage) error {
	ws, err := uuidOf(u.WorkspaceID)
	if err != nil {
		return err
	}
	node, err := uuidOf(u.NodeID)
	if err != nil {
		return err
	}
	return s.q.AddPlatformModelUsage(ctx, db.AddPlatformModelUsageParams{
		WorkspaceID: ws, NodeID: node, UsageDay: date(u.Day),
		InputTokens: u.Input, OutputTokens: u.Output, CacheReadTokens: u.CacheRead,
		CacheWriteTokens: u.CacheWrite, CostMicroUsd: u.CostMicroUSD,
	})
}

// usageJSON is the usage object of the Messages API. Output is a pointer so a
// delta without the field does not reset the count.
type usageJSON struct {
	InputTokens              int64  `json:"input_tokens"`
	OutputTokens             *int64 `json:"output_tokens"`
	CacheCreationInputTokens int64  `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64  `json:"cache_read_input_tokens"`
}

type eventJSON struct {
	Type    string `json:"type"`
	Message struct {
		Usage *usageJSON `json:"usage"`
	} `json:"message"`
	Usage *usageJSON `json:"usage"`
}

// maxSSELine bounds the line buffer; a longer line is skipped.
const maxSSELine = 1 << 20

// streamUsage reads usage out of a server-sent-event stream as it passes. It
// keeps one partial line, not the stream. Input and cache tokens come from
// message_start. Output tokens in message_delta are cumulative, so the last
// value wins and the values are never added.
type streamUsage struct {
	line       []byte
	overflowed bool
	start      tokenUsage
	startOut   int64
	deltaOut   int64
	sawDelta   bool
}

// Write implements io.Writer and never fails.
func (s *streamUsage) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if s.overflowed || len(s.line)+len(p) > maxSSELine {
				s.overflowed, s.line = true, s.line[:0]
			} else {
				s.line = append(s.line, p...)
			}
			break
		}
		if s.overflowed || len(s.line)+i > maxSSELine {
			s.overflowed = false
		} else {
			s.line = append(s.line, p[:i]...)
			s.handle(s.line)
		}
		s.line = s.line[:0]
		p = p[i+1:]
	}
	return n, nil
}

func (s *streamUsage) handle(line []byte) {
	line = bytes.TrimSuffix(line, []byte("\r"))
	rest, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return
	}
	var ev eventJSON
	if json.Unmarshal(bytes.TrimSpace(rest), &ev) != nil {
		return
	}
	switch ev.Type {
	case "message_start":
		if u := ev.Message.Usage; u != nil {
			s.start = tokenUsage{Input: u.InputTokens, CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens}
			if u.OutputTokens != nil {
				s.startOut = *u.OutputTokens
			}
		}
	case "message_delta":
		if u := ev.Usage; u != nil && u.OutputTokens != nil {
			s.deltaOut, s.sawDelta = *u.OutputTokens, true
		}
	}
}

// usage returns what the stream reported so far. Without a message_delta the
// output count of message_start stands.
func (s *streamUsage) usage() tokenUsage {
	u := s.start
	u.Output = s.startOut
	if s.sawDelta {
		u.Output = s.deltaOut
	}
	return u
}

// jsonUsage reads the usage of a response that is not a stream.
func jsonUsage(body []byte) (tokenUsage, bool) {
	var ev eventJSON
	if json.Unmarshal(body, &ev) != nil || ev.Usage == nil {
		return tokenUsage{}, false
	}
	u := tokenUsage{Input: ev.Usage.InputTokens, CacheRead: ev.Usage.CacheReadInputTokens, CacheWrite: ev.Usage.CacheCreationInputTokens}
	if ev.Usage.OutputTokens != nil {
		u.Output = *ev.Usage.OutputTokens
	}
	return u, true
}
