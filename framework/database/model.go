package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// condition 是一条 WHERE 条件及其参数，多条条件之间用 AND 连接。
type condition struct {
	clause string
	args   []any
}

// offsetOnlyLimit 用于只有 Offset 没有 Limit 的场景，兼容 MySQL（MySQL 要求 OFFSET 必须搭配 LIMIT）。
var offsetOnlyLimit = int(^uint(0) >> 1)

// Model 是链式查询/写入构造器，用法参考 GoFrame gdb.Model，底层由 GORM 执行：
//
//	db.Model("user").Ctx(ctx).Fields("id", "name").Where("status", 1).OrderDesc("id").Limit(10).All()
//	db.Model("user").Ctx(ctx).Data(map[string]any{"name": "gt"}).Insert()
//	db.Model("user").Ctx(ctx).Where("id", 1).Data(...).Update()
//	db.Model("user").Ctx(ctx).Where("id", 1).Delete()
//
// Model 不是并发安全的，每次查询请新建一个 Model。
// 所有值都通过 ? 占位符传参；Where/WhereIn/Fields/OrderAsc/OrderDesc 的列名会做标识符校验。
type Model struct {
	db         *DB
	runner     runner
	ctx        context.Context
	table      string
	fields     []string
	conditions []condition
	orders     []string
	limit      int
	offset     int
	hasLimit   bool
	data       map[string]any
	primaryKey string
	err        error

	// 关联预加载：显式声明的（HasMany/HasOne/BelongsTo/BelongsToMany）
	// 与 Scan 时按结构体 orm:"with:..." 标签解析的（With/WithAll）。
	relations []relation
	withNames []string
	withAll   bool
}

func newModel(db *DB, r runner, table string, usePrefix bool) *Model {
	m := &Model{db: db, runner: r, ctx: context.Background()}
	table = strings.TrimSpace(table)
	if table == "" || !validIdentifier(table) {
		m.err = fmt.Errorf("database: 非法表名 %q", table)
		return m
	}
	if usePrefix && db.prefix != "" {
		table = db.prefix + table
	}
	m.table = table
	return m
}

// Ctx 绑定查询上下文，日志会自动继承其中的 request_id 等字段。
func (m *Model) Ctx(ctx context.Context) *Model {
	if ctx != nil {
		m.ctx = ctx
	}
	return m
}

// Fields 指定查询列，例如 Fields("id", "name") 或 Fields("id, name")。
func (m *Model) Fields(fields ...string) *Model {
	if m.err != nil {
		return m
	}
	for _, field := range fields {
		for _, part := range strings.Split(field, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if !validFieldExpr(part) {
				m.err = fmt.Errorf("database: 非法查询字段 %q", part)
				return m
			}
			m.fields = append(m.fields, part)
		}
	}
	return m
}

// Where 追加一个 AND 条件，支持以下写法：
//
//	Where("id", 1)                          -> id = ?
//	Where("id", []int{1, 2})                -> id IN (?, ?)
//	Where("age >", 18)                      -> age > ?
//	Where("name LIKE ?", "%gt%")            -> 含 ? 时按原始条件处理
//	Where("deleted_at IS NULL")             -> 不传值时按原始条件处理
func (m *Model) Where(column string, value ...any) *Model {
	if m.err != nil {
		return m
	}
	column = strings.TrimSpace(column)
	if column == "" {
		m.err = errors.New("database: Where 条件不能为空")
		return m
	}
	if len(value) == 0 {
		m.conditions = append(m.conditions, condition{clause: column})
		return m
	}
	if len(value) == 1 && isSliceValue(value[0]) {
		return m.WhereIn(column, value[0])
	}
	if isRawCondition(column) {
		clause := column
		if !strings.Contains(clause, "?") {
			clause += " ?"
		}
		m.conditions = append(m.conditions, condition{clause: clause, args: append([]any(nil), value...)})
		return m
	}
	if !validIdentifier(column) {
		m.err = fmt.Errorf("database: 非法列名 %q", column)
		return m
	}
	if len(value) != 1 {
		m.err = fmt.Errorf("database: 列 %s 只接受一个值，多值请使用 WhereIn", column)
		return m
	}
	m.conditions = append(m.conditions, condition{clause: column + " = ?", args: []any{value[0]}})
	return m
}

// WhereIn 追加 IN 条件；空切片生成 1 = 0（恒不命中），不产生非法 SQL。
func (m *Model) WhereIn(column string, values any) *Model {
	return m.whereIn("WhereIn", column, values, "IN", "1 = 0")
}

// WhereNotIn 追加 NOT IN 条件；空切片不产生限制（1 = 1）。
func (m *Model) WhereNotIn(column string, values any) *Model {
	return m.whereIn("WhereNotIn", column, values, "NOT IN", "1 = 1")
}

func (m *Model) whereIn(method, column string, values any, operator, emptyClause string) *Model {
	if m.err != nil {
		return m
	}
	column = strings.TrimSpace(column)
	if !validIdentifier(column) {
		m.err = fmt.Errorf("database: 非法列名 %q", column)
		return m
	}
	list, ok := toSlice(values)
	if !ok {
		m.err = fmt.Errorf("database: %s 的 values 必须是切片或数组，得到 %T", method, values)
		return m
	}
	if len(list) == 0 {
		m.conditions = append(m.conditions, condition{clause: emptyClause})
		return m
	}
	placeholders := make([]string, len(list))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	m.conditions = append(m.conditions, condition{
		clause: column + " " + operator + " (" + strings.Join(placeholders, ", ") + ")",
		args:   list,
	})
	return m
}

// WhereNull 追加 IS NULL 条件。
func (m *Model) WhereNull(column string) *Model {
	return m.whereNull("WhereNull", column, "IS NULL")
}

// WhereNotNull 追加 IS NOT NULL 条件。
func (m *Model) WhereNotNull(column string) *Model {
	return m.whereNull("WhereNotNull", column, "IS NOT NULL")
}

func (m *Model) whereNull(method, column, operator string) *Model {
	if m.err != nil {
		return m
	}
	column = strings.TrimSpace(column)
	if !validIdentifier(column) {
		m.err = fmt.Errorf("database: 非法列名 %q", column)
		return m
	}
	m.conditions = append(m.conditions, condition{clause: column + " " + operator})
	return m
}

// Order 追加原始排序表达式（如 "id DESC"），内容由调用方保证可信。
func (m *Model) Order(orders ...string) *Model {
	for _, order := range orders {
		order = strings.TrimSpace(order)
		if order != "" {
			m.orders = append(m.orders, order)
		}
	}
	return m
}

// OrderAsc 按列升序排序，列名做标识符校验。
func (m *Model) OrderAsc(column string) *Model {
	return m.orderBy(column, "ASC")
}

// OrderDesc 按列降序排序，列名做标识符校验。
func (m *Model) OrderDesc(column string) *Model {
	return m.orderBy(column, "DESC")
}

func (m *Model) orderBy(column, direction string) *Model {
	if m.err != nil {
		return m
	}
	column = strings.TrimSpace(column)
	if !validIdentifier(column) {
		m.err = fmt.Errorf("database: 非法排序列 %q", column)
		return m
	}
	m.orders = append(m.orders, column+" "+direction)
	return m
}

// Limit 设置返回条数上限。
func (m *Model) Limit(limit int) *Model {
	if m.err != nil {
		return m
	}
	if limit < 0 {
		m.err = errors.New("database: Limit 不能为负数")
		return m
	}
	m.limit = limit
	m.hasLimit = true
	return m
}

// Offset 设置跳过的条数。
func (m *Model) Offset(offset int) *Model {
	if m.err != nil {
		return m
	}
	if offset < 0 {
		m.err = errors.New("database: Offset 不能为负数")
		return m
	}
	m.offset = offset
	return m
}

// Page 按页码分页（页码从 1 开始）。
func (m *Model) Page(page, size int) *Model {
	if m.err != nil {
		return m
	}
	if size <= 0 {
		m.err = errors.New("database: 分页大小必须大于 0")
		return m
	}
	if page < 1 {
		page = 1
	}
	m.offset = (page - 1) * size
	m.limit = size
	m.hasLimit = true
	return m
}

// Data 设置 Insert/Update 的数据，支持 map[string]any、Record 或结构体（db 标签优先，默认字段名转 snake_case）。
func (m *Model) Data(data any) *Model {
	if m.err != nil {
		return m
	}
	values, err := toDataMap(data)
	if err != nil {
		m.err = err
		return m
	}
	for column := range values {
		if !validIdentifier(column) {
			m.err = fmt.Errorf("database: 非法列名 %q", column)
			return m
		}
	}
	m.data = values
	return m
}

// One 查询单行，没有数据时返回 nil, nil。
func (m *Model) One() (Record, error) {
	if err := m.checkTagWith(); err != nil {
		return nil, err
	}
	return m.fetchOne()
}

// All 查询多行。
func (m *Model) All() (Records, error) {
	if err := m.checkTagWith(); err != nil {
		return nil, err
	}
	return m.fetchAll()
}

// fetchOne 是 One 的内部实现，不做 With/WithAll 限制，供 Scan 复用。
func (m *Model) fetchOne() (Record, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	ctx, span := m.startDBSpan(m.ctx, "query", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	tx := m.applyLimit(m.applyOrders(m.applyFields(m.baseQuery(ctx, cap))), 1)
	var rows []map[string]any
	res := tx.Find(&rows)
	m.db.logCaptured(ctx, cap, res.Error)
	if res.Error != nil {
		recordDBSpan(span, cap, res.Error, 0, "")
		return nil, res.Error
	}
	recordDBSpan(span, cap, nil, int64(len(rows)), "db.rows_returned")
	if len(rows) == 0 {
		return nil, nil
	}
	records := toRecords(rows[:1])
	if len(m.relations) > 0 {
		if err := m.loadRelations(records, m.relations); err != nil {
			return nil, err
		}
	}
	return records[0], nil
}

// fetchAll 是 All 的内部实现，不做 With/WithAll 限制，供 Scan 复用。
func (m *Model) fetchAll() (Records, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	ctx, span := m.startDBSpan(m.ctx, "query", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	tx := m.applyLimit(m.applyOrders(m.applyFields(m.baseQuery(ctx, cap))), 0)
	var rows []map[string]any
	res := tx.Find(&rows)
	m.db.logCaptured(ctx, cap, res.Error)
	if res.Error != nil {
		recordDBSpan(span, cap, res.Error, 0, "")
		return nil, res.Error
	}
	recordDBSpan(span, cap, nil, int64(len(rows)), "db.rows_returned")
	records := toRecords(rows)
	if len(records) > 0 && len(m.relations) > 0 {
		if err := m.loadRelations(records, m.relations); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// Value 查询单行单列的值，没有数据时返回 nil, nil。
func (m *Model) Value(column string) (any, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	if err := m.checkTagWith(); err != nil {
		return nil, err
	}
	column = strings.TrimSpace(column)
	if !validIdentifier(column) {
		return nil, fmt.Errorf("database: 非法列名 %q", column)
	}
	ctx, span := m.startDBSpan(m.ctx, "query", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	tx := m.baseQuery(ctx, cap).Select(column)
	tx = m.applyLimit(m.applyOrders(tx), 1)
	var rows []map[string]any
	res := tx.Find(&rows)
	m.db.logCaptured(ctx, cap, res.Error)
	if res.Error != nil {
		recordDBSpan(span, cap, res.Error, 0, "")
		return nil, res.Error
	}
	recordDBSpan(span, cap, nil, int64(len(rows)), "db.rows_returned")
	if len(rows) == 0 {
		return nil, nil
	}
	record := toRecords(rows[:1])[0]
	if value, ok := recordColumn(record, column); ok {
		return value, nil
	}
	// 带表名限定的列（如 users.name）结果集列名只有 name，单列查询直接返回唯一值。
	if len(record) == 1 {
		for _, value := range record {
			return value, nil
		}
	}
	return nil, nil
}

// Count 统计行数；不传列名时统计 COUNT(*)，忽略 Order 与分页参数。
func (m *Model) Count(column ...string) (int, error) {
	if err := m.check(); err != nil {
		return 0, err
	}
	if err := m.checkTagWith(); err != nil {
		return 0, err
	}
	col := ""
	if len(column) > 0 && strings.TrimSpace(column[0]) != "" {
		col = strings.TrimSpace(column[0])
		if !validIdentifier(col) {
			return 0, fmt.Errorf("database: 非法列名 %q", col)
		}
	}
	ctx, span := m.startDBSpan(m.ctx, "query", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	tx := m.baseQuery(ctx, cap)
	if col != "" {
		// 显式构造 COUNT(col)，兼容带表名限定的列（如 users.id）；
		// GORM 的 Count 只对单个普通列名自动生成 COUNT(col)。
		tx = tx.Select("COUNT(" + col + ")")
	}
	var count int64
	res := tx.Count(&count)
	m.db.logCaptured(ctx, cap, res.Error)
	if res.Error != nil {
		recordDBSpan(span, cap, res.Error, 0, "")
		return 0, res.Error
	}
	recordDBSpan(span, cap, nil, count, "db.rows_returned")
	return int(count), nil
}

// PrimaryKey 指定主键列名，默认 "id"。
// 目前用于 PostgreSQL 下 InsertAndGetID 的 RETURNING 子句（表主键不是 id 时使用）。
func (m *Model) PrimaryKey(column string) *Model {
	if m.err != nil {
		return m
	}
	column = strings.TrimSpace(column)
	if !validIdentifier(column) {
		m.err = fmt.Errorf("database: 非法主键列 %q", column)
		return m
	}
	m.primaryKey = column
	return m
}

// Insert 执行 INSERT，需要先通过 Data 设置数据。
func (m *Model) Insert() (sql.Result, error) {
	if err := m.checkInsert(); err != nil {
		return nil, err
	}
	ctx, span := m.startDBSpan(m.ctx, "insert", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	// GORM Create(map) 会在写入成功后把自增主键写回传入的 map（key 为 "@id" 或主键列），
	// 这里传副本，避免污染 Model.data 与调用方传入的 map。
	values := cloneDataMap(m.data)
	tx := m.runner.gormSession(ctx, cap, m.db.dryRun).Table(m.table).
		Clauses(gorm.WithResult()).
		Create(values)
	m.db.logCaptured(ctx, cap, tx.Error)
	if tx.Error != nil {
		recordDBSpan(span, cap, tx.Error, 0, "")
		return nil, tx.Error
	}
	if m.db.dryRun {
		span.SetAttr("dry_run", true)
		recordDBSpan(span, cap, nil, -1, "")
		return dryRunResult{}, nil
	}
	recordDBSpan(span, cap, nil, tx.RowsAffected, "db.rows_affected")
	return statementResult(tx), nil
}

// InsertAndGetID 执行 INSERT 并返回自增主键。
// PostgreSQL 的 pgx 驱动不支持 LastInsertId，这里使用 RETURNING 子句取回主键（列名默认 id，可用 PrimaryKey 指定）。
func (m *Model) InsertAndGetID() (int64, error) {
	if m.db != nil && m.db.isPostgres() {
		return m.insertAndGetIDReturning()
	}
	result, err := m.Insert()
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (m *Model) checkInsert() error {
	if err := m.check(); err != nil {
		return err
	}
	if err := m.checkTagWith(); err != nil {
		return err
	}
	if len(m.data) == 0 {
		return errors.New("database: Insert 需要先调用 Data 设置数据")
	}
	return nil
}

// insertAndGetIDReturning 通过 RETURNING 子句取回主键，供 PostgreSQL 使用。
func (m *Model) insertAndGetIDReturning() (int64, error) {
	if err := m.checkInsert(); err != nil {
		return 0, err
	}
	pk := m.primaryKey
	if pk == "" {
		pk = "id"
	}
	if !validIdentifier(pk) {
		return 0, fmt.Errorf("database: 非法主键列 %q", pk)
	}
	ctx, span := m.startDBSpan(m.ctx, "insert", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	values := cloneDataMap(m.data)
	// 传入 map 副本：GORM 的 RETURNING 会把返回的主键列扫描回该 map。
	tx := m.runner.gormSession(ctx, cap, m.db.dryRun).Table(m.table).
		Clauses(clause.Returning{Columns: []clause.Column{{Name: pk}}}).
		Create(values)
	m.db.logCaptured(ctx, cap, tx.Error)
	if tx.Error != nil {
		recordDBSpan(span, cap, tx.Error, 0, "")
		return 0, tx.Error
	}
	if m.db.dryRun {
		span.SetAttr("dry_run", true)
		recordDBSpan(span, cap, nil, -1, "")
		return 0, nil
	}
	recordDBSpan(span, cap, nil, tx.RowsAffected, "db.rows_affected")
	value, ok := recordColumn(Record(values), pk)
	if !ok || value == nil {
		return 0, fmt.Errorf("database: 表 %s 的 RETURNING 未返回主键列 %s", m.table, pk)
	}
	id, err := insertIDToInt64(value)
	if err != nil {
		return 0, fmt.Errorf("database: 表 %s 的返回主键 %s=%v 无法转为 int64: %w", m.table, pk, value, err)
	}
	return id, nil
}

// Update 执行 UPDATE，需要 Data 数据与 Where 条件；整表更新请显式使用 DB.Exec。
func (m *Model) Update() (sql.Result, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	if err := m.checkTagWith(); err != nil {
		return nil, err
	}
	if len(m.data) == 0 {
		return nil, errors.New("database: Update 需要先调用 Data 设置数据")
	}
	if len(m.conditions) == 0 {
		return nil, errors.New("database: Update 必须带 Where 条件（整表更新请使用 DB.Exec）")
	}
	ctx, span := m.startDBSpan(m.ctx, "update", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	tx := m.baseQuery(ctx, cap).
		Clauses(gorm.WithResult()).
		Updates(m.data)
	m.db.logCaptured(ctx, cap, tx.Error)
	if tx.Error != nil {
		recordDBSpan(span, cap, tx.Error, 0, "")
		return nil, tx.Error
	}
	if m.db.dryRun {
		span.SetAttr("dry_run", true)
		recordDBSpan(span, cap, nil, -1, "")
		return dryRunResult{}, nil
	}
	recordDBSpan(span, cap, nil, tx.RowsAffected, "db.rows_affected")
	return statementResult(tx), nil
}

// Delete 执行 DELETE，必须带 Where 条件；整表删除请显式使用 DB.Exec。
func (m *Model) Delete() (sql.Result, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	if err := m.checkTagWith(); err != nil {
		return nil, err
	}
	if len(m.conditions) == 0 {
		return nil, errors.New("database: Delete 必须带 Where 条件（整表删除请使用 DB.Exec）")
	}
	ctx, span := m.startDBSpan(m.ctx, "delete", "db.table", m.table)
	defer span.End()
	cap := newCaptureLogger(m.db)
	tx := m.baseQuery(ctx, cap).
		Clauses(gorm.WithResult()).
		Delete(&map[string]any{})
	m.db.logCaptured(ctx, cap, tx.Error)
	if tx.Error != nil {
		recordDBSpan(span, cap, tx.Error, 0, "")
		return nil, tx.Error
	}
	if m.db.dryRun {
		span.SetAttr("dry_run", true)
		recordDBSpan(span, cap, nil, -1, "")
		return dryRunResult{}, nil
	}
	recordDBSpan(span, cap, nil, tx.RowsAffected, "db.rows_affected")
	return statementResult(tx), nil
}

// Scan 把查询结果映射到结构体或结构体切片：
//
//	var users []User
//	err := db.Model("user").Ctx(ctx).Where("status", 1).Scan(&users)
//
//	var user User
//	err := db.Model("user").Ctx(ctx).Where("id", 1).Scan(&user)
//
// 列名匹配规则：db 标签 > 字段名转 snake_case；大小写与下划线不敏感；
// NULL 扫描到非指针字段时保留零值，扫描到指针字段时为 nil。
// 配合 With/WithAll 或 HasMany/HasOne/BelongsTo/BelongsToMany 时，关联结果会自动填充到嵌套结构体字段。
func (m *Model) Scan(dest any) error {
	if err := m.check(); err != nil {
		return err
	}
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("database: Scan 需要传入非 nil 指针")
	}
	elem := rv.Elem()
	switch elem.Kind() {
	case reflect.Slice:
		elemType := elem.Type().Elem()
		isPtr := elemType.Kind() == reflect.Pointer
		baseType := elemType
		if isPtr {
			baseType = elemType.Elem()
		}
		if baseType.Kind() != reflect.Struct {
			return fmt.Errorf("database: Scan 目标切片元素必须是结构体，得到 %s", elemType)
		}
		tagRels, err := m.tagRelationsForType(baseType)
		if err != nil {
			return err
		}
		records, err := m.fetchAll()
		if err != nil {
			return err
		}
		if len(records) > 0 && len(tagRels) > 0 {
			if err := m.loadRelations(records, tagRels); err != nil {
				return err
			}
		}
		slice := reflect.MakeSlice(elem.Type(), 0, len(records))
		for _, record := range records {
			item := reflect.New(baseType)
			if err := assignRecord(record, item.Elem()); err != nil {
				return err
			}
			if isPtr {
				slice = reflect.Append(slice, item)
			} else {
				slice = reflect.Append(slice, item.Elem())
			}
		}
		elem.Set(slice)
		return nil
	case reflect.Struct:
		tagRels, err := m.tagRelationsForType(elem.Type())
		if err != nil {
			return err
		}
		record, err := m.fetchOne()
		if err != nil {
			return err
		}
		if record == nil {
			return nil
		}
		if len(tagRels) > 0 {
			records := Records{record}
			if err := m.loadRelations(records, tagRels); err != nil {
				return err
			}
		}
		return assignRecord(record, elem)
	default:
		return fmt.Errorf("database: Scan 目标必须是结构体指针或结构体切片指针，得到 %T", dest)
	}
}

func (m *Model) check() error {
	if m.err != nil {
		return m.err
	}
	if m.db == nil || m.runner == nil {
		return errors.New("database: Model 未绑定连接")
	}
	return nil
}

func (m *Model) checkTagWith() error {
	if len(m.withNames) > 0 || m.withAll {
		return errors.New("database: With/WithAll 需要配合 Scan 到结构体使用")
	}
	return nil
}

// baseQuery 创建带表名与全部 WHERE 条件的 GORM 查询。
func (m *Model) baseQuery(ctx context.Context, cap *captureLogger) *gorm.DB {
	tx := m.runner.gormSession(ctx, cap, m.db.dryRun).Table(m.table)
	for _, cond := range m.conditions {
		if len(cond.args) > 0 {
			tx = tx.Where(cond.clause, cond.args...)
		} else {
			tx = tx.Where(cond.clause)
		}
	}
	return tx
}

func (m *Model) applyFields(tx *gorm.DB) *gorm.DB {
	if len(m.fields) > 0 {
		tx = tx.Select(m.fields)
	}
	return tx
}

func (m *Model) applyOrders(tx *gorm.DB) *gorm.DB {
	for _, order := range m.orders {
		tx = tx.Order(order)
	}
	return tx
}

// applyLimit 应用分页；forceLimit > 0 时用 forceLimit 覆盖用户设置的条数（One/Value 固定 1 条）。
func (m *Model) applyLimit(tx *gorm.DB, forceLimit int) *gorm.DB {
	limit, hasLimit := m.limit, m.hasLimit
	if forceLimit > 0 {
		limit, hasLimit = forceLimit, true
	}
	if hasLimit {
		tx = tx.Limit(limit)
	} else if m.offset > 0 {
		// 只有 OFFSET 时 MySQL 要求搭配 LIMIT，使用最大整数兼容 MySQL/SQLite/PostgreSQL。
		tx = tx.Limit(offsetOnlyLimit)
	}
	if m.offset > 0 {
		tx = tx.Offset(m.offset)
	}
	return tx
}
