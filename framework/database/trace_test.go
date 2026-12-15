package database

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/pdxrlj/gt/framework/logx"
	"github.com/pdxrlj/gt/framework/trace"
)

func initDBTraceTest(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Level: "debug", Output: &buf})
	if err := trace.Init(trace.Config{Enabled: true, Mode: trace.ModeLocal, ServiceName: "test"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = trace.Shutdown(context.Background())
		slog.SetDefault(previous)
	})
	return &buf
}

func decodeDBTraceLogs(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode log %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func findDBSpans(logs []map[string]any, name string) []map[string]any {
	var out []map[string]any
	for _, m := range logs {
		if m[logx.KeyEvent] == string(logx.EventTraceSpan) && m["name"] == name {
			out = append(out, m)
		}
	}
	return out
}

func TestModelAndRawSQLTracing(t *testing.T) {
	buf := initDBTraceTest(t)
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, age INTEGER)`); err != nil {
		t.Fatal(err)
	}
	// 建表语句本身也应有原生 SQL Span。
	logs := decodeDBTraceLogs(t, buf.String())
	execSpans := findDBSpans(logs, "db.exec")
	if len(execSpans) != 1 {
		t.Fatalf("db.exec spans = %d: %s", len(execSpans), buf.String())
	}
	if execSpans[0]["db.statement"] == nil || execSpans[0]["db.system"] != "sqlite" {
		t.Fatalf("db.exec span = %+v", execSpans[0])
	}

	buf.Reset()
	if _, err := db.Model("users").Ctx(ctx).Data(map[string]any{"name": "alice", "age": 30}).Insert(); err != nil {
		t.Fatal(err)
	}
	records, err := db.Model("users").Ctx(ctx).Where("name", "alice").All()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("records = %d", len(records))
	}
	if _, err := db.GetOne(ctx, "SELECT name FROM users WHERE id = ?", 1); err != nil {
		t.Fatal(err)
	}

	logs = decodeDBTraceLogs(t, buf.String())
	insertSpans := findDBSpans(logs, "db.insert")
	if len(insertSpans) != 1 {
		t.Fatalf("db.insert spans = %d: %s", len(insertSpans), buf.String())
	}
	if insertSpans[0]["db.table"] != "users" || insertSpans[0]["db.rows_affected"] != float64(1) {
		t.Fatalf("db.insert span = %+v", insertSpans[0])
	}
	if sqlText, _ := insertSpans[0]["db.statement"].(string); !strings.Contains(sqlText, "INSERT INTO") {
		t.Fatalf("insert sql = %q", sqlText)
	}
	querySpans := findDBSpans(logs, "db.query")
	if len(querySpans) != 2 {
		t.Fatalf("db.query spans = %d: %s", len(querySpans), buf.String())
	}
	var modelQuery, rawQuery map[string]any
	for _, sp := range querySpans {
		if sp["db.table"] == "users" {
			modelQuery = sp
		} else {
			rawQuery = sp
		}
	}
	if modelQuery == nil || modelQuery["db.rows_returned"] != float64(1) {
		t.Fatalf("model query span = %+v", modelQuery)
	}
	if rawQuery == nil || rawQuery["db.operation"] != "QUERY" || rawQuery["db.statement"] == nil {
		t.Fatalf("raw query span = %+v", rawQuery)
	}
	// 框架 Model / 原生 SQL 已手工埋点，GORM 回调不应重复生成 gorm.* Span。
	if gormSpans := findDBSpans(logs, "gorm.create"); len(gormSpans) != 0 {
		t.Fatalf("unexpected gorm.create span: %+v", gormSpans)
	}
	if gormSpans := findDBSpans(logs, "gorm.query"); len(gormSpans) != 0 {
		t.Fatalf("unexpected gorm.query span: %+v", gormSpans)
	}
}

func TestTransactionAndDirectGormTracing(t *testing.T) {
	buf := initDBTraceTest(t)
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, age INTEGER)`); err != nil {
		t.Fatal(err)
	}
	buf.Reset()

	err := db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Model("users").Ctx(ctx).Data(map[string]any{"name": "bob", "age": 20}).Insert()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// 事务回滚路径：回调返回错误，Span 标记为 error 且 action=ROLLBACK。
	rollbackErr := errors.New("rollback me")
	err = db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		if _, err := tx.Model("users").Ctx(ctx).Data(map[string]any{"name": "temp", "age": 1}).Insert(); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("tx err = %v", err)
	}

	// 直接使用 GORM：应通过回调自动生成 gorm.* Span。
	if err := db.Gorm().WithContext(ctx).Table("users").Create(map[string]any{"name": "carol", "age": 25}).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Gorm().WithContext(ctx).Table("users").Count(&count).Error; err != nil {
		t.Fatal(err)
	}

	logs := decodeDBTraceLogs(t, buf.String())
	txSpans := findDBSpans(logs, "db.transaction")
	if len(txSpans) != 2 {
		t.Fatalf("db.transaction spans = %d: %s", len(txSpans), buf.String())
	}
	var commitSpan, rollbackSpan map[string]any
	for _, sp := range txSpans {
		if sp["db.transaction.action"] == "COMMIT" {
			commitSpan = sp
		}
		if sp["db.transaction.action"] == "ROLLBACK" {
			rollbackSpan = sp
		}
	}
	if commitSpan == nil || commitSpan["span_status"] != "ok" {
		t.Fatalf("commit span = %+v", commitSpan)
	}
	if rollbackSpan == nil || rollbackSpan["span_status"] != "error" || rollbackSpan["err"] != rollbackErr.Error() {
		t.Fatalf("rollback span = %+v", rollbackSpan)
	}
	// 事务内的 Model Insert 是事务 Span 的子 Span。
	insertSpans := findDBSpans(logs, "db.insert")
	if len(insertSpans) != 2 {
		t.Fatalf("db.insert spans = %d: %s", len(insertSpans), buf.String())
	}
	commitID, _ := commitSpan["span_id"].(string)
	if insertSpans[0]["parent_span_id"] != commitID {
		t.Fatalf("tx insert parent = %v, want %s", insertSpans[0]["parent_span_id"], commitID)
	}

	gormCreate := findDBSpans(logs, "gorm.create")
	if len(gormCreate) != 1 {
		t.Fatalf("gorm.create spans = %d: %s", len(gormCreate), buf.String())
	}
	if gormCreate[0]["db.statement"] == nil || gormCreate[0]["db.rows_affected"] != float64(1) {
		t.Fatalf("gorm.create span = %+v", gormCreate[0])
	}
	gormQuery := findDBSpans(logs, "gorm.query")
	if len(gormQuery) != 1 {
		t.Fatalf("gorm.query spans = %d: %s", len(gormQuery), buf.String())
	}
	if gormQuery[0]["db.statement"] == nil {
		t.Fatalf("gorm.query span = %+v", gormQuery[0])
	}
}
