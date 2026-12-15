package database

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// runner 抽象 *DB 与 *Tx 共用的执行能力，Model 通过它既能在连接上执行也能在事务中执行。
type runner interface {
	execContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	queryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	gormSession(ctx context.Context, l gormlogger.Interface, dryRun bool) *gorm.DB
}

// sessionFunc 返回带上下文、日志捕获与 dryRun 设置的 GORM 会话。
type sessionFunc func(ctx context.Context, l gormlogger.Interface, dryRun bool) *gorm.DB

func (db *DB) gormSession(ctx context.Context, l gormlogger.Interface, dryRun bool) *gorm.DB {
	if ctx == nil {
		ctx = context.Background()
	}
	return db.gormDB.Session(&gorm.Session{
		Context: ctx,
		Logger:  l,
		DryRun:  dryRun || db.dryRun,
	})
}

func (db *DB) execContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.execGorm(ctx, db.gormSession, query, args)
}

func (db *DB) queryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.queryGorm(ctx, db.gormSession, query, args)
}

// execGorm 通过 GORM 执行原生写语句，SQL 日志由 DB.logSQL 统一输出。
func (db *DB) execGorm(ctx context.Context, session sessionFunc, query string, args []any) (sql.Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	query = db.rebindQuery(query)
	ctx, span := db.startRawSpan(ctx, "exec", "EXEC", query)
	defer span.End()
	start := time.Now()
	if db.dryRun {
		span.SetAttr("dry_run", true)
		db.logSQL(ctx, query, args, time.Since(start), true, -1, nil)
		return dryRunResult{}, nil
	}
	tx := session(ctx, discardGormLogger, false).Clauses(gorm.WithResult()).Exec(query, args...)
	cost := time.Since(start)
	if tx.Error != nil {
		span.MarkError(tx.Error)
		db.logSQL(ctx, query, args, cost, false, -1, tx.Error)
		return nil, tx.Error
	}
	span.SetAttr("db.rows_affected", tx.RowsAffected)
	db.logSQL(ctx, query, args, cost, false, tx.RowsAffected, nil)
	return statementResult(tx), nil
}

// queryGorm 通过 GORM 执行原生查询并返回 *sql.Rows。
func (db *DB) queryGorm(ctx context.Context, session sessionFunc, query string, args []any) (*sql.Rows, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	query = db.rebindQuery(query)
	ctx, span := db.startRawSpan(ctx, "query", "QUERY", query)
	defer span.End()
	start := time.Now()
	if db.dryRun {
		span.SetAttr("dry_run", true)
		db.logSQL(ctx, query, args, time.Since(start), true, -1, nil)
		return nil, ErrDryRun
	}
	rows, err := session(ctx, discardGormLogger, false).Raw(query, args...).Rows()
	cost := time.Since(start)
	if err != nil {
		span.MarkError(err)
	}
	db.logSQL(ctx, query, args, cost, false, -1, err)
	return rows, err
}

// rebindQuery 把 ? 占位符转换为 PostgreSQL 的 $1、$2 ...，跳过引号内的问号。
// 用于原生 SQL 入口；Model 链式查询由 GORM 方言自行处理占位符。
func (db *DB) rebindQuery(query string) string {
	if !db.dollar || !strings.Contains(query, "?") {
		return query
	}
	return rebindDollar(query)
}

// rebindDollar 把 ? 占位符转换为 PostgreSQL 的 $1、$2 ...，跳过引号与注释内的问号。
func rebindDollar(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	var quote byte
	for i := 0; i < len(query); i++ {
		c := query[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && quote == '\'' && i+1 < len(query) {
				i++
				b.WriteByte(query[i])
				continue
			}
			if c == quote {
				// 连续两个引号是转义，仍处于引号内。
				if i+1 < len(query) && query[i+1] == quote {
					i++
					b.WriteByte(query[i])
					continue
				}
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
			b.WriteByte(c)
		case '-':
			// 行注释 -- ... 原样保留到行尾，不转换其中的问号。
			if i+1 < len(query) && query[i+1] == '-' {
				end := strings.IndexByte(query[i:], '\n')
				if end < 0 {
					b.WriteString(query[i:])
					return b.String()
				}
				b.WriteString(query[i : i+end])
				i += end - 1
				continue
			}
			b.WriteByte(c)
		case '/':
			// 块注释 /* ... */ 原样保留。
			if i+1 < len(query) && query[i+1] == '*' {
				end := strings.Index(query[i+2:], "*/")
				if end < 0 {
					b.WriteString(query[i:])
					return b.String()
				}
				b.WriteString(query[i : i+2+end+2])
				i += 2 + end + 1
				continue
			}
			b.WriteByte(c)
		case '?':
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

type dryRunResult struct{}

func (dryRunResult) LastInsertId() (int64, error) { return 0, nil }

func (dryRunResult) RowsAffected() (int64, error) { return 0, nil }

// gormResult 在 GORM 未返回底层 sql.Result 时兜底实现 sql.Result。
type gormResult struct{ affected int64 }

func (r gormResult) LastInsertId() (int64, error) { return 0, nil }

func (r gormResult) RowsAffected() (int64, error) { return r.affected, nil }

// statementResult 从 GORM 执行结果中取回底层 sql.Result，取不到时按 RowsAffected 兜底。
func statementResult(tx *gorm.DB) sql.Result {
	if tx.Statement != nil && tx.Statement.Result != nil && tx.Statement.Result.Result != nil {
		return tx.Statement.Result.Result
	}
	return gormResult{affected: tx.RowsAffected}
}

func scanRecord(rows *sql.Rows, columns []string) (Record, error) {
	values := make([]any, len(columns))
	ptrs := make([]any, len(columns))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	record := make(Record, len(columns))
	for i, column := range columns {
		if b, ok := values[i].([]byte); ok {
			record[column] = string(b)
			continue
		}
		record[column] = values[i]
	}
	return record, nil
}

func getOne(ctx context.Context, r runner, query string, args ...any) (Record, error) {
	rows, err := r.queryContext(ctx, query, args...)
	if err != nil {
		if errors.Is(err, ErrDryRun) {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if !rows.Next() {
		return nil, rows.Err()
	}
	return scanRecord(rows, columns)
}

func getAll(ctx context.Context, r runner, query string, args ...any) (Records, error) {
	rows, err := r.queryContext(ctx, query, args...)
	if err != nil {
		if errors.Is(err, ErrDryRun) {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	records := make(Records, 0, 8)
	for rows.Next() {
		record, err := scanRecord(rows, columns)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func getValue(ctx context.Context, r runner, query string, args ...any) (any, error) {
	rows, err := r.queryContext(ctx, query, args...)
	if err != nil {
		if errors.Is(err, ErrDryRun) {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, nil
	}
	if !rows.Next() {
		return nil, rows.Err()
	}
	values := make([]any, len(columns))
	ptrs := make([]any, len(columns))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	if b, ok := values[0].([]byte); ok {
		return string(b), nil
	}
	return values[0], nil
}

func getCount(ctx context.Context, r runner, query string, args ...any) (int, error) {
	value, err := getValue(ctx, r, query, args...)
	if err != nil {
		return 0, err
	}
	return int(toInt64(value)), nil
}
