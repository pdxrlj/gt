package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/pdxrlj/gt/framework/logx"
	"github.com/pdxrlj/gt/framework/trace"
)

// Tx 是事务句柄，只在 Transaction 的回调内有效。
// 回调内应使用 tx 上的方法或 tx.Model(...) 执行 SQL，不要使用外层 DB，否则语句不会在事务内。
type Tx struct {
	db *DB
	tx *gorm.DB
}

// Transaction 在事务中执行 fn：
//
//   - fn 返回 nil 时提交；
//   - fn 返回错误或发生 panic 时回滚，panic 会继续向上抛出；
//   - 不支持嵌套事务，回调内不要再调用 DB.Transaction。
//
// dryRun 模式下只打印 BEGIN/COMMIT/ROLLBACK 与 SQL 日志，不真正开启事务。
func (db *DB) Transaction(ctx context.Context, fn func(ctx context.Context, tx *Tx) error) error {
	if fn == nil {
		return errors.New("database: 事务回调不能为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, span := trace.Start(ctx, "db.transaction",
		trace.WithKind(trace.KindClient),
		trace.WithAttrs("db.system", db.dbSystem(), "db.group", db.group))
	ctx = trace.MarkInstrumented(ctx)
	defer span.End()
	finish := func(action string, err error) {
		span.SetAttr("db.transaction.action", action)
		if err != nil {
			span.MarkError(err)
		}
	}
	if db.dryRun {
		span.SetAttr("dry_run", true)
		db.logTx(ctx, "BEGIN")
		tx := &Tx{db: db}
		if err := fn(ctx, tx); err != nil {
			db.logTx(ctx, "ROLLBACK")
			finish("ROLLBACK", err)
			return err
		}
		db.logTx(ctx, "COMMIT")
		finish("COMMIT", nil)
		return nil
	}

	gormTx := db.gormDB.WithContext(ctx).Begin()
	if gormTx.Error != nil {
		db.logTxError(ctx, "BEGIN", gormTx.Error)
		finish("BEGIN", gormTx.Error)
		return gormTx.Error
	}
	db.logTx(ctx, "BEGIN")

	done := false
	defer func() {
		if r := recover(); r != nil {
			if !done {
				_ = gormTx.Rollback().Error
				db.logTx(ctx, "ROLLBACK")
				span.MarkError(fmt.Errorf("panic: %v", r))
				span.SetAttr("db.transaction.action", "ROLLBACK")
			}
			panic(r)
		}
	}()

	if err := fn(ctx, &Tx{db: db, tx: gormTx}); err != nil {
		if rbErr := gormTx.Rollback().Error; rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			logx.At(ctx, logModule, logx.EventDBTransaction, "事务回滚失败").
				Str("group", db.group).Err(rbErr).Error()
		}
		done = true
		db.logTx(ctx, "ROLLBACK")
		finish("ROLLBACK", err)
		return err
	}

	if err := gormTx.Commit().Error; err != nil {
		db.logTxError(ctx, "COMMIT", err)
		done = true
		finish("COMMIT", err)
		return err
	}
	done = true
	db.logTx(ctx, "COMMIT")
	finish("COMMIT", nil)
	return nil
}

func (db *DB) logTx(ctx context.Context, action string) {
	if !db.debug && !db.dryRun {
		return
	}
	entry := logx.At(ctx, logModule, logx.EventDBTransaction, "数据库事务").
		Str("group", db.group).Str("action", action)
	if db.dryRun {
		entry = entry.Bool("dry_run", true)
	}
	entry.Info()
}

func (db *DB) logTxError(ctx context.Context, action string, err error) {
	logx.At(ctx, logModule, logx.EventDBTransaction, "数据库事务失败").
		Str("group", db.group).Str("action", action).Err(err).Error()
}

// Std 返回底层 *sql.Tx（dryRun 模式下返回 nil）。
func (t *Tx) Std() *sql.Tx {
	if t.tx == nil || t.tx.Statement == nil {
		return nil
	}
	sqlTx, _ := t.tx.Statement.ConnPool.(*sql.Tx)
	return sqlTx
}

// Gorm 返回事务内的 *gorm.DB（dryRun 模式下返回 nil）。
func (t *Tx) Gorm() *gorm.DB { return t.tx }

func (t *Tx) gormSession(ctx context.Context, l gormlogger.Interface, dryRun bool) *gorm.DB {
	if t.tx == nil {
		return t.db.gormSession(ctx, l, dryRun)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return t.tx.Session(&gorm.Session{
		Context: ctx,
		Logger:  l,
		DryRun:  dryRun || t.db.dryRun,
	})
}

func (t *Tx) execContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.db.execGorm(ctx, t.gormSession, query, args)
}

func (t *Tx) queryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.db.queryGorm(ctx, t.gormSession, query, args)
}

// Exec 在事务内执行写操作。
func (t *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.execContext(ctx, query, args...)
}

// Query 在事务内执行查询，调用方负责关闭 *sql.Rows。
func (t *Tx) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.queryContext(ctx, query, args...)
}

// GetOne 在事务内查询单行，没有数据时返回 nil, nil。
func (t *Tx) GetOne(ctx context.Context, query string, args ...any) (Record, error) {
	return getOne(ctx, t, query, args...)
}

// GetAll 在事务内查询多行。
func (t *Tx) GetAll(ctx context.Context, query string, args ...any) (Records, error) {
	return getAll(ctx, t, query, args...)
}

// GetValue 在事务内查询单行单列的值。
func (t *Tx) GetValue(ctx context.Context, query string, args ...any) (any, error) {
	return getValue(ctx, t, query, args...)
}

// GetCount 在事务内执行 COUNT 查询。
func (t *Tx) GetCount(ctx context.Context, query string, args ...any) (int, error) {
	return getCount(ctx, t, query, args...)
}

// Model 在事务内创建带表前缀的链式模型。
func (t *Tx) Model(table string) *Model {
	return newModel(t.db, t, table, true)
}

// Table 在事务内创建不带表前缀的链式模型。
func (t *Tx) Table(table string) *Model {
	return newModel(t.db, t, table, false)
}
