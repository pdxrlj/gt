package database

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type relationKind int

const (
	relMany relationKind = iota
	relSingle
	relManyToMany
)

// relation 描述一个关联预加载：父记录字段 -> 子表查询 -> 结果写回 Record。
type relation struct {
	kind         relationKind
	key          string // 写入父记录（以及 Scan 时匹配结构体字段）的键名
	fieldName    string // orm 标签解析时的结构体字段名，用于 With("Orders") 匹配
	table        string // 关联表名（不含前缀，加载时按 Model 规则自动加前缀）
	foreignKey   string // 关联表列：一对多/一对一为外键；多对多为关联表匹配列
	localKey     string // 当前表列
	joinTable    string // 多对多中间表
	joinLocalKey string // 中间表中指向当前表的列
	joinForeign  string // 中间表中指向关联表的列
}

// HasMany 声明一对多关联：关联表 table 的 foreignKey 列匹配当前表的 localKey 列（默认 id）。
// 查询结果会写入每条父记录的 table 键（类型 Records）；Scan 到结构体时自动填充对应的切片字段。
//
//	db.Model("user").HasMany("orders", "user_id").All()
func (m *Model) HasMany(table, foreignKey string, localKey ...string) *Model {
	return m.addRelation(relation{
		kind:       relMany,
		key:        strings.TrimSpace(table),
		table:      strings.TrimSpace(table),
		foreignKey: strings.TrimSpace(foreignKey),
		localKey:   firstKey(localKey, "id"),
	})
}

// HasOne 声明一对一关联：关联表 table 的 foreignKey 列匹配当前表的 localKey 列（默认 id）。
// 查询结果会写入每条父记录的 table 键（类型 Record，无匹配时为 nil）。
//
//	db.Model("user").HasOne("profile", "user_id").All()
func (m *Model) HasOne(table, foreignKey string, localKey ...string) *Model {
	return m.addRelation(relation{
		kind:       relSingle,
		key:        strings.TrimSpace(table),
		table:      strings.TrimSpace(table),
		foreignKey: strings.TrimSpace(foreignKey),
		localKey:   firstKey(localKey, "id"),
	})
}

// BelongsTo 声明从属关联：当前表的 localColumn 列匹配关联表 table 的 ownerColumn 列（默认 id）。
// 查询结果会写入每条父记录的 table 键（类型 Record，无匹配时为 nil）。
//
//	db.Model("order").BelongsTo("user", "user_id").All()
func (m *Model) BelongsTo(table, localColumn string, ownerColumn ...string) *Model {
	return m.addRelation(relation{
		kind:       relSingle,
		key:        strings.TrimSpace(table),
		table:      strings.TrimSpace(table),
		foreignKey: firstKey(ownerColumn, "id"),
		localKey:   strings.TrimSpace(localColumn),
	})
}

// BelongsToMany 声明多对多关联：通过 joinTable 中间表关联 table 表。
// joinLocalKey 是中间表中指向当前表的列，joinForeignKey 是中间表中指向关联表的列；
// localKey 是当前表匹配列（默认 id），foreignKey 是关联表匹配列（默认 id）。
//
//	db.Model("user").BelongsToMany("roles", "user_role", "user_id", "role_id", "id", "id").All()
func (m *Model) BelongsToMany(table, joinTable, joinLocalKey, joinForeignKey, localKey, foreignKey string) *Model {
	return m.addRelation(relation{
		kind:         relManyToMany,
		key:          strings.TrimSpace(table),
		table:        strings.TrimSpace(table),
		foreignKey:   firstKey([]string{foreignKey}, "id"),
		localKey:     firstKey([]string{localKey}, "id"),
		joinTable:    strings.TrimSpace(joinTable),
		joinLocalKey: strings.TrimSpace(joinLocalKey),
		joinForeign:  strings.TrimSpace(joinForeignKey),
	})
}

// firstKey 返回可变参数中第一个非空值（去除空白），为空时返回 fallback。
func firstKey(values []string, fallback string) string {
	if len(values) > 0 {
		if v := strings.TrimSpace(values[0]); v != "" {
			return v
		}
	}
	return fallback
}

func (m *Model) addRelation(rel relation) *Model {
	if m.err != nil {
		return m
	}
	if rel.table == "" || !validIdentifier(rel.table) {
		m.err = fmt.Errorf("database: 非法关联表名 %q", rel.table)
		return m
	}
	if rel.foreignKey == "" || !validIdentifier(rel.foreignKey) {
		m.err = fmt.Errorf("database: 关联 %s 的关联列非法 %q", rel.table, rel.foreignKey)
		return m
	}
	if rel.localKey == "" || !validIdentifier(rel.localKey) {
		m.err = fmt.Errorf("database: 关联 %s 的当前表列非法 %q", rel.table, rel.localKey)
		return m
	}
	if rel.kind == relManyToMany {
		if rel.joinTable == "" || !validIdentifier(rel.joinTable) {
			m.err = fmt.Errorf("database: 多对多关联 %s 的中间表名非法 %q", rel.table, rel.joinTable)
			return m
		}
		if rel.joinLocalKey == "" || !validIdentifier(rel.joinLocalKey) {
			m.err = fmt.Errorf("database: 多对多关联 %s 的中间表列非法 %q", rel.table, rel.joinLocalKey)
			return m
		}
		if rel.joinForeign == "" || !validIdentifier(rel.joinForeign) {
			m.err = fmt.Errorf("database: 多对多关联 %s 的中间表列非法 %q", rel.table, rel.joinForeign)
			return m
		}
	}
	m.relations = append(m.relations, rel)
	return m
}

// With 指定 Scan 到结构体时需要预加载的关联字段名（字段需带 orm:"with:..." 标签）。
//
//	type User struct {
//		ID     int64   `db:"id"`
//		Orders []Order `orm:"with:user_id"`
//	}
//	db.Model("user").With("Orders").Scan(&users)
func (m *Model) With(relations ...string) *Model {
	if m.err != nil {
		return m
	}
	for _, name := range relations {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		m.withNames = append(m.withNames, name)
	}
	return m
}

// WithAll 预加载目标结构体上所有带 orm:"with:..." 标签的关联字段。
func (m *Model) WithAll() *Model {
	if m.err != nil {
		return m
	}
	m.withAll = true
	return m
}

// Preload 是 With 的别名，贴近 GORM 的使用习惯。
func (m *Model) Preload(relations ...string) *Model {
	return m.With(relations...)
}

// orm 标签写法：orm:"with:user_id"（关联表 user_id = 当前表 id）
// 或 orm:"with:id=company_id"（关联表 id = 当前表 company_id）；
// 可用 table:orders 覆盖关联表名（默认取字段名转 snake_case）。
func parseORMTag(tag string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.FieldsFunc(tag, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t'
	}) {
		key, value, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	return out
}

func relationFromField(field reflect.StructField) (relation, bool, error) {
	tag := field.Tag.Get("orm")
	if tag == "" {
		return relation{}, false, nil
	}
	opts := parseORMTag(tag)
	with := opts["with"]
	if with == "" {
		return relation{}, false, nil
	}
	relatedCol, localCol, hasEq := strings.Cut(with, "=")
	relatedCol = strings.TrimSpace(relatedCol)
	localCol = strings.TrimSpace(localCol)
	if !hasEq || localCol == "" {
		localCol = "id"
	}
	if !validIdentifier(relatedCol) {
		return relation{}, false, fmt.Errorf("database: 字段 %s 的 orm with 标签列名非法 %q", field.Name, relatedCol)
	}
	if !validIdentifier(localCol) {
		return relation{}, false, fmt.Errorf("database: 字段 %s 的 orm with 标签列名非法 %q", field.Name, localCol)
	}
	table := opts["table"]
	if table == "" {
		table = toSnake(field.Name)
	}
	if !validIdentifier(table) {
		return relation{}, false, fmt.Errorf("database: 字段 %s 的关联表名非法 %q", field.Name, table)
	}
	key := fieldColumnName(field)
	if key == "" {
		return relation{}, false, nil
	}

	kind := relSingle
	ft := field.Type
	for ft.Kind() == reflect.Pointer {
		ft = ft.Elem()
	}
	switch ft.Kind() {
	case reflect.Slice, reflect.Array:
		elem := ft.Elem()
		for elem.Kind() == reflect.Pointer {
			elem = elem.Elem()
		}
		if elem.Kind() != reflect.Struct {
			return relation{}, false, fmt.Errorf("database: 字段 %s 的关联切片元素必须是结构体", field.Name)
		}
		kind = relMany
	case reflect.Struct:
		if ft == timeType {
			return relation{}, false, fmt.Errorf("database: 字段 %s 是 time.Time，不能作为关联字段", field.Name)
		}
	default:
		return relation{}, false, fmt.Errorf("database: 字段 %s 的 orm with 标签只能用于结构体、结构体指针或结构体切片", field.Name)
	}
	return relation{
		kind:       kind,
		key:        key,
		fieldName:  field.Name,
		table:      table,
		foreignKey: relatedCol,
		localKey:   localCol,
	}, true, nil
}

// tagRelationsForType 按 With/WithAll 解析目标结构体上的 orm:"with:..." 关联。
func (m *Model) tagRelationsForType(t reflect.Type) ([]relation, error) {
	if len(m.withNames) == 0 && !m.withAll {
		return nil, nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, errors.New("database: With/WithAll 只能用于结构体或结构体切片")
	}
	all := make([]relation, 0)
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		rel, ok, err := relationFromField(field)
		if err != nil {
			return nil, err
		}
		if ok {
			all = append(all, rel)
		}
	}
	if m.withAll {
		return all, nil
	}
	selected := make([]relation, 0, len(m.withNames))
	used := make([]bool, len(m.withNames))
	for _, rel := range all {
		matched := false
		for i, want := range m.withNames {
			if strings.EqualFold(want, rel.fieldName) || normalizeName(want) == normalizeName(rel.key) {
				if !matched {
					selected = append(selected, rel)
					matched = true
				}
				used[i] = true
			}
		}
	}
	for i, want := range m.withNames {
		if !used[i] {
			return nil, fmt.Errorf("database: 关联 %q 未在 %s 中定义（字段需要 orm:\"with:...\" 标签）", want, t.Name())
		}
	}
	return selected, nil
}

func (m *Model) relationModel(table string) *Model {
	child := newModel(m.db, m.runner, table, true)
	child.ctx = m.ctx
	return child
}

func (m *Model) loadRelations(records Records, rels []relation) error {
	for _, rel := range rels {
		if err := m.loadRelation(records, rel); err != nil {
			return err
		}
	}
	return nil
}

func (m *Model) loadRelation(records Records, rel relation) error {
	if len(records) == 0 {
		return nil
	}
	switch rel.kind {
	case relMany, relSingle:
		values := collectRelationValues(records, rel.localKey)
		if len(values) == 0 {
			attachEmptyRelation(records, rel)
			return nil
		}
		children, err := m.relationModel(rel.table).WhereIn(rel.foreignKey, values).fetchAll()
		if err != nil {
			return err
		}
		grouped := make(map[string]Records, len(children))
		for _, child := range children {
			fk, _ := recordColumn(child, rel.foreignKey)
			key := relationValueKey(fk)
			grouped[key] = append(grouped[key], child)
		}
		for _, parent := range records {
			local, _ := recordColumn(parent, rel.localKey)
			list := grouped[relationValueKey(local)]
			if rel.kind == relMany {
				if list == nil {
					list = Records{}
				}
				parent[rel.key] = list
				continue
			}
			if len(list) > 0 {
				parent[rel.key] = list[0]
			} else {
				parent[rel.key] = nil
			}
		}
		return nil

	case relManyToMany:
		values := collectRelationValues(records, rel.localKey)
		if len(values) == 0 {
			attachEmptyRelation(records, rel)
			return nil
		}
		joins, err := m.relationModel(rel.joinTable).
			Fields(rel.joinLocalKey, rel.joinForeign).
			WhereIn(rel.joinLocalKey, values).
			fetchAll()
		if err != nil {
			return err
		}
		if len(joins) == 0 {
			for _, parent := range records {
				parent[rel.key] = Records{}
			}
			return nil
		}
		relatedValues := make([]any, 0, len(joins))
		seen := make(map[string]bool, len(joins))
		for _, join := range joins {
			value, _ := recordColumn(join, rel.joinForeign)
			if value == nil {
				continue
			}
			key := relationValueKey(value)
			if seen[key] {
				continue
			}
			seen[key] = true
			relatedValues = append(relatedValues, value)
		}
		related, err := m.relationModel(rel.table).WhereIn(rel.foreignKey, relatedValues).fetchAll()
		if err != nil {
			return err
		}
		relatedByKey := make(map[string]Record, len(related))
		for _, record := range related {
			value, _ := recordColumn(record, rel.foreignKey)
			relatedByKey[relationValueKey(value)] = record
		}
		byParent := make(map[string]Records)
		for _, join := range joins {
			local, _ := recordColumn(join, rel.joinLocalKey)
			foreign, _ := recordColumn(join, rel.joinForeign)
			record, ok := relatedByKey[relationValueKey(foreign)]
			if !ok {
				continue
			}
			key := relationValueKey(local)
			byParent[key] = append(byParent[key], record)
		}
		for _, parent := range records {
			local, _ := recordColumn(parent, rel.localKey)
			list := byParent[relationValueKey(local)]
			if list == nil {
				list = Records{}
			}
			parent[rel.key] = list
		}
		return nil
	}
	return nil
}

func attachEmptyRelation(records Records, rel relation) {
	for _, parent := range records {
		if rel.kind == relMany || rel.kind == relManyToMany {
			parent[rel.key] = Records{}
		} else {
			parent[rel.key] = nil
		}
	}
}

func collectRelationValues(records Records, column string) []any {
	values := make([]any, 0, len(records))
	seen := make(map[string]bool, len(records))
	for _, record := range records {
		value, ok := recordColumn(record, column)
		if !ok || value == nil {
			continue
		}
		key := relationValueKey(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		values = append(values, value)
	}
	return values
}

// relationValueKey 生成用于分组匹配的规范化键，保证 int64(1) 与 1 等数值类型一致。
func relationValueKey(value any) string {
	switch v := value.(type) {
	case nil:
		return "\x00nil"
	case string:
		return "s:" + v
	case []byte:
		return "s:" + string(v)
	case bool:
		if v {
			return "b:1"
		}
		return "b:0"
	case time.Time:
		return "t:" + v.Format(time.RFC3339Nano)
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "n:" + strconv.FormatInt(rv.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "n:" + strconv.FormatUint(rv.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return "f:" + strconv.FormatFloat(rv.Float(), 'f', -1, 64)
	}
	return "v:" + fmt.Sprint(value)
}
