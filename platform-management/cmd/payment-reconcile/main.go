// Command payment-reconcile compares a bank statement CSV with the platform's
// orders and payment notices. It only reads: every query runs in a READ ONLY
// transaction, and it makes no call to a bank or to SePay.
//
//	DATABASE_URL=... payment-reconcile --statement file.csv --from 2025-03-01 --to 2025-03-31 [--currency vnd]
//	    [--col-date date] [--col-amount amount] [--col-description description]
//	    [--col-reference reference] [--delimiter ,]
//
// The database is DATABASE_URL only; it has no default and is never printed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/internal/statement"
)

// Every SQL text of this command. A test checks that each one is a SELECT.
const (
	queryOrders = `
SELECT transfer_code, amount, status, paid_at
FROM billing_order
WHERE currency = $1
  AND (transfer_code = ANY($2)
       OR (paid_at IS NOT NULL AND status IN ('paid', 'refunded') AND paid_at >= $3 AND paid_at < $4))`

	queryNotices = `
SELECT transfer_code, amount, received_at
FROM payment_notice
WHERE currency = $1
  AND (transfer_code = ANY($2) OR (received_at >= $3 AND received_at < $4))`
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "payment-reconcile:", err)
		os.Exit(1)
	}
}

type options struct {
	statementPath string
	from, to      string
	currency      string
	cols          statement.Columns
	delimiter     rune
}

func parseFlags(args []string) (options, error) {
	var o options
	var delim string
	fs := flag.NewFlagSet("payment-reconcile", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.statementPath, "statement", "", "đường dẫn file CSV sao kê (bắt buộc)")
	fs.StringVar(&o.from, "from", "", "ngày bắt đầu YYYY-MM-DD (bắt buộc)")
	fs.StringVar(&o.to, "to", "", "ngày kết thúc YYYY-MM-DD, gồm cả ngày này (bắt buộc)")
	fs.StringVar(&o.currency, "currency", "vnd", "loại tiền")
	fs.StringVar(&o.cols.Date, "col-date", statement.DefaultColumns.Date, "tên cột ngày")
	fs.StringVar(&o.cols.Amount, "col-amount", statement.DefaultColumns.Amount, "tên cột số tiền")
	fs.StringVar(&o.cols.Description, "col-description", statement.DefaultColumns.Description, "tên cột mô tả")
	fs.StringVar(&o.cols.Reference, "col-reference", statement.DefaultColumns.Reference, "tên cột mã tham chiếu")
	fs.StringVar(&delim, "delimiter", ",", "ký tự phân cách cột CSV")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if o.statementPath == "" {
		return o, errors.New("thiếu --statement")
	}
	for name, v := range map[string]string{"--from": o.from, "--to": o.to} {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return o, fmt.Errorf("%s phải có dạng YYYY-MM-DD", name)
		}
	}
	if o.from > o.to {
		return o, errors.New("--from sau --to")
	}
	if len([]rune(delim)) != 1 {
		return o, errors.New("--delimiter phải là một ký tự")
	}
	o.delimiter = []rune(delim)[0]
	o.currency = strings.ToLower(strings.TrimSpace(o.currency))
	return o, nil
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	o, err := parseFlags(args)
	if err != nil {
		return err
	}
	dsn := getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("chưa đặt DATABASE_URL")
	}
	f, err := os.Open(o.statementPath)
	if err != nil {
		return fmt.Errorf("không mở được file sao kê: %w", errors.Unwrap(err))
	}
	res, err := statement.Parse(f, o.cols, o.delimiter)
	f.Close()
	if err != nil {
		return err
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("DATABASE_URL không đọc được")
	}
	defer pool.Close()
	orders, notices, err := load(ctx, pool, o, res.Txns)
	if err != nil {
		return err
	}
	rep := statement.Match(res.Txns, orders, notices, o.from, o.to)
	render(out, o, res, rep)
	return nil
}

// beginReadOnly starts the transaction every query of this command runs in.
func beginReadOnly(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("không mở được giao dịch chỉ đọc: %w", err)
	}
	return tx, nil
}

// load reads the orders and notices for the statement's codes and for the
// period. Day boundaries are midnight in statement.Location.
func load(ctx context.Context, pool *pgxpool.Pool, o options, txns []statement.Txn) ([]statement.Order, []statement.Notice, error) {
	start, _ := time.ParseInLocation("2006-01-02", o.from, statement.Location)
	end, _ := time.ParseInLocation("2006-01-02", o.to, statement.Location)
	end = end.AddDate(0, 0, 1)
	codes := []string{}
	seen := map[string]bool{}
	for _, t := range txns {
		if t.Code != "" && !seen[t.Code] {
			seen[t.Code] = true
			codes = append(codes, t.Code)
		}
	}

	tx, err := beginReadOnly(ctx, pool)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)

	var orders []statement.Order
	rows, err := tx.Query(ctx, queryOrders, o.currency, codes, start, end)
	if err != nil {
		return nil, nil, fmt.Errorf("đọc đơn hàng: %w", err)
	}
	for rows.Next() {
		var ord statement.Order
		var paidAt *time.Time
		if err := rows.Scan(&ord.Code, &ord.Amount, &ord.Status, &paidAt); err != nil {
			rows.Close()
			return nil, nil, fmt.Errorf("đọc đơn hàng: %w", err)
		}
		if paidAt != nil && (ord.Status == "paid" || ord.Status == "refunded") {
			ord.Paid = true
			ord.PaidOn = paidAt.In(statement.Location).Format("2006-01-02")
		}
		orders = append(orders, ord)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("đọc đơn hàng: %w", err)
	}

	var notices []statement.Notice
	rows, err = tx.Query(ctx, queryNotices, o.currency, codes, start, end)
	if err != nil {
		return nil, nil, fmt.Errorf("đọc thông báo thanh toán: %w", err)
	}
	for rows.Next() {
		var n statement.Notice
		var at time.Time
		if err := rows.Scan(&n.Code, &n.Amount, &at); err != nil {
			rows.Close()
			return nil, nil, fmt.Errorf("đọc thông báo thanh toán: %w", err)
		}
		n.ReceivedOn = at.In(statement.Location).Format("2006-01-02")
		notices = append(notices, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("đọc thông báo thanh toán: %w", err)
	}
	return orders, notices, nil
}

// money formats an amount with dots between thousands.
func money(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// render writes the report. It prints no description and no payer name; the
// reference is already masked by the parser.
func render(w io.Writer, o options, res statement.Result, rep statement.Report) {
	cur := strings.ToUpper(o.currency)
	fmt.Fprintf(w, "Đối soát sao kê %s đến %s (%s). Giao dịch vào: %d, bỏ qua tiền ra: %d.\n", o.from, o.to, cur, len(res.Txns), res.Outgoing)

	fmt.Fprintf(w, "\nA. Có mã đơn nhưng không có đơn đã thanh toán và không có thông báo thanh toán: %d giao dịch, tổng %s %s\n", len(rep.Unmatched), money(statement.Sum(rep.Unmatched)), cur)
	for _, t := range rep.Unmatched {
		fmt.Fprintf(w, "  dòng %d | %s | %s %s | %s | tham chiếu %s\n", t.Line, t.Day, money(t.Amount), cur, t.Code, t.Reference)
	}

	var stuckSum int64
	for _, s := range rep.StuckPending {
		stuckSum += s.Order.Amount
	}
	fmt.Fprintf(w, "\nB. Đơn vẫn pending nhưng sao kê có giao dịch cùng mã và số tiền: %d đơn, tổng %s %s\n", len(rep.StuckPending), money(stuckSum), cur)
	for _, s := range rep.StuckPending {
		fmt.Fprintf(w, "  %s | %s %s | dòng sao kê %d, ngày %s\n", s.Order.Code, money(s.Order.Amount), cur, s.Txn.Line, s.Txn.Day)
	}

	fmt.Fprintf(w, "\nC. Ngày có tổng lệch giữa sao kê, thông báo thanh toán và đơn đã thanh toán: %d ngày\n", len(rep.Days))
	for _, d := range rep.Days {
		fmt.Fprintf(w, "  %s | sao kê %s | thông báo %s | đơn đã thanh toán %s | sao kê - thông báo %s\n",
			d.Day, money(d.Statement), money(d.Notices), money(d.Paid), money(d.Statement-d.Notices))
	}

	if len(rep.Ambiguous) > 0 {
		fmt.Fprintf(w, "\nLưu ý: %d giao dịch có hai mã đơn khác nhau trong mô tả, chưa so khớp:\n", len(rep.Ambiguous))
		for _, t := range rep.Ambiguous {
			fmt.Fprintf(w, "  dòng %d | %s | %s %s\n", t.Line, t.Day, money(t.Amount), cur)
		}
	}
}
