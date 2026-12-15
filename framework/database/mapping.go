package database

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

func isSliceValue(value any) bool {
	if value == nil {
		return false
	}
	t := reflect.TypeOf(value)
	if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
		return false // []byte 按单个值处理
	}
	return t.Kind() == reflect.Slice || t.Kind() == reflect.Array
}

func toSlice(values any) ([]any, bool) {
	if values == nil {
		return nil, false
	}
	rv := reflect.ValueOf(values)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	if rv.Kind() == reflect.Slice && rv.IsNil() {
		return []any{}, true
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

func isRawCondition(column string) bool {
	if strings.Contains(column, "?") {
		return true
	}
	upper := strings.ToUpper(strings.TrimSpace(column))
	if upper == "" {
		return false
	}
	for _, suffix := range []string{"=", "<", ">", " LIKE", " NOT LIKE", " IS NULL", " IS NOT NULL"} {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

func validFieldExpr(expr string) bool {
	if expr == "*" {
		return true
	}
	parts := strings.Fields(expr)
	switch len(parts) {
	case 1:
		return validIdentifier(parts[0])
	case 3:
		return strings.EqualFold(parts[1], "AS") && validIdentifier(parts[0]) && validIdentifier(parts[2])
	default:
		return false
	}
}

func cloneDataMap(data map[string]any) map[string]any {
	out := make(map[string]any, len(data))
	for key, value := range data {
		out[key] = value
	}
	return out
}

// toDataMap 把 map、Record 或结构体转成 列名 -> 值。
func toDataMap(data any) (map[string]any, error) {
	switch v := data.(type) {
	case nil:
		return nil, errors.New("database: Data 数据不能为空")
	case Record:
		if len(v) == 0 {
			return nil, errors.New("database: Data 数据不能为空")
		}
		return v.Map(), nil
	case map[string]any:
		if len(v) == 0 {
			return nil, errors.New("database: Data 数据不能为空")
		}
		return cloneDataMap(v), nil
	}
	rv := reflect.ValueOf(data)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, errors.New("database: Data 不能是 nil 指针")
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("database: Data 的 map key 必须是 string，得到 %s", rv.Type().Key())
		}
		if rv.Len() == 0 {
			return nil, errors.New("database: Data 数据不能为空")
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[iter.Key().String()] = iter.Value().Interface()
		}
		return out, nil
	case reflect.Struct:
		out := make(map[string]any)
		collectDataFields(rv, out)
		if len(out) == 0 {
			return nil, errors.New("database: Data 结构体没有可写入的字段")
		}
		return out, nil
	default:
		return nil, fmt.Errorf("database: Data 只支持 map、Record 或结构体，得到 %T", data)
	}
}

func collectDataFields(rv reflect.Value, out map[string]any) {
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		if field.PkgPath != "" {
			continue
		}
		tag := field.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if field.Anonymous && field.Type.Kind() == reflect.Struct && tag == "" {
			collectDataFields(rv.Field(i), out)
			continue
		}
		name := tag
		if comma := strings.IndexByte(name, ','); comma >= 0 {
			name = name[:comma]
		}
		if name == "" {
			name = toSnake(field.Name)
		}
		if name == "" || !validIdentifier(name) {
			continue
		}
		out[name] = rv.Field(i).Interface()
	}
}

func toSnake(name string) string {
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
				if prev >= 'a' && prev <= 'z' || prev >= '0' && prev <= '9' || prev >= 'A' && prev <= 'Z' && nextLower {
					b.WriteByte('_')
				}
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func normalizeName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "_", "")
	name = strings.ReplaceAll(name, "-", "")
	return name
}

// structFieldIndex 把结构体字段映射为 归一化列名 -> 字段索引路径（支持匿名嵌入）。
func structFieldIndex(t reflect.Type) map[string][]int {
	out := make(map[string][]int)
	collectFieldIndex(t, nil, out)
	return out
}

func collectFieldIndex(t reflect.Type, prefix []int, out map[string][]int) {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		index := append(append([]int(nil), prefix...), i)
		tag := field.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if field.Anonymous && field.Type.Kind() == reflect.Struct && tag == "" {
			collectFieldIndex(field.Type, index, out)
			continue
		}
		name := fieldColumnName(field)
		if name == "" {
			continue
		}
		out[normalizeName(name)] = index
	}
}

// fieldColumnName 返回字段对应的列名：db 标签优先，否则字段名转 snake_case。
func fieldColumnName(field reflect.StructField) string {
	tag := field.Tag.Get("db")
	if comma := strings.IndexByte(tag, ','); comma >= 0 {
		tag = tag[:comma]
	}
	if tag == "-" {
		return ""
	}
	if tag != "" {
		return tag
	}
	return toSnake(field.Name)
}

func fieldByIndexAlloc(v reflect.Value, index []int) reflect.Value {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !v.CanSet() {
					return reflect.Value{}
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct {
			return reflect.Value{}
		}
		v = v.Field(x)
	}
	return v
}

func assignRecord(record Record, dst reflect.Value) error {
	fields := structFieldIndex(dst.Type())
	for column, value := range record {
		index, ok := fields[normalizeName(column)]
		if !ok {
			continue
		}
		field := fieldByIndexAlloc(dst, index)
		if !field.IsValid() || !field.CanSet() {
			continue
		}
		if err := setFieldValue(field, value); err != nil {
			return fmt.Errorf("database: 列 %s 赋值失败: %w", column, err)
		}
	}
	return nil
}

var (
	timeType    = reflect.TypeOf(time.Time{})
	recordType  = reflect.TypeOf(Record{})
	recordsType = reflect.TypeOf(Records{})
)

func setFieldValue(field reflect.Value, value any) error {
	if !field.CanSet() {
		return nil
	}
	if value == nil {
		field.SetZero()
		return nil
	}
	// 关联预加载结果：Record / Records 自动转换到嵌套结构体、切片或 map。
	switch v := value.(type) {
	case Records:
		return setRecordsField(field, v)
	case Record:
		return setRecordField(field, v)
	}
	if field.Kind() == reflect.Pointer {
		elem := reflect.New(field.Type().Elem())
		if err := setFieldValue(elem.Elem(), value); err != nil {
			return err
		}
		field.Set(elem)
		return nil
	}
	rv := reflect.ValueOf(value)
	if rv.Type().AssignableTo(field.Type()) {
		field.Set(rv)
		return nil
	}
	if field.Kind() == reflect.Interface {
		field.Set(rv)
		return nil
	}
	if field.Type() == timeType {
		if t, ok := value.(time.Time); ok {
			field.Set(reflect.ValueOf(t))
			return nil
		}
		if t := parseTimeString(toString(value)); !t.IsZero() {
			field.Set(reflect.ValueOf(t))
			return nil
		}
		return fmt.Errorf("无法把 %v 转为 time.Time", value)
	}
	switch field.Kind() {
	case reflect.String:
		field.SetString(toString(value))
	case reflect.Bool:
		field.SetBool(toBool(value))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		field.SetInt(toInt64(value))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n := toInt64(value)
		if n < 0 {
			return fmt.Errorf("负数 %d 无法写入无符号字段 %s", n, field.Type())
		}
		field.SetUint(uint64(n))
	case reflect.Float32, reflect.Float64:
		field.SetFloat(toFloat64(value))
	case reflect.Slice:
		if field.Type().Elem().Kind() == reflect.Uint8 {
			field.SetBytes([]byte(toString(value)))
			return nil
		}
		return fmt.Errorf("不支持的字段类型 %s", field.Type())
	default:
		return fmt.Errorf("不支持的字段类型 %s", field.Type())
	}
	return nil
}

// setRecordsField 把一对多关联结果 Records 写入切片、map 或接口字段。
func setRecordsField(field reflect.Value, records Records) error {
	if field.Type() == recordsType {
		field.Set(reflect.ValueOf(records))
		return nil
	}
	if field.Kind() == reflect.Interface {
		field.Set(reflect.ValueOf(records))
		return nil
	}
	if field.Kind() == reflect.Pointer {
		if field.Type().Elem().Kind() != reflect.Slice {
			return fmt.Errorf("无法把一对多关联结果写入 %s", field.Type())
		}
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		return setRecordsField(field.Elem(), records)
	}
	if field.Kind() != reflect.Slice {
		return fmt.Errorf("无法把一对多关联结果写入 %s", field.Type())
	}
	elemType := field.Type().Elem()
	isPtr := elemType.Kind() == reflect.Pointer
	baseType := elemType
	if isPtr {
		baseType = elemType.Elem()
	}
	switch baseType.Kind() {
	case reflect.Struct:
		slice := reflect.MakeSlice(field.Type(), 0, len(records))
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
		field.Set(slice)
		return nil
	case reflect.Map:
		if baseType.Key().Kind() != reflect.String {
			return fmt.Errorf("无法把一对多关联结果写入 %s", field.Type())
		}
		slice := reflect.MakeSlice(field.Type(), 0, len(records))
		for _, record := range records {
			mv := reflect.ValueOf(record.Map())
			if !mv.Type().AssignableTo(baseType) {
				if !mv.Type().ConvertibleTo(baseType) {
					return fmt.Errorf("无法把关联结果写入 %s", field.Type())
				}
				mv = mv.Convert(baseType)
			}
			if isPtr {
				item := reflect.New(baseType)
				item.Elem().Set(mv)
				slice = reflect.Append(slice, item)
			} else {
				slice = reflect.Append(slice, mv)
			}
		}
		field.Set(slice)
		return nil
	default:
		return fmt.Errorf("无法把一对多关联结果写入 %s", field.Type())
	}
}

// setRecordField 把一对一/从属关联结果 Record 写入结构体、指针、map 或接口字段。
func setRecordField(field reflect.Value, record Record) error {
	if field.Type() == recordType {
		field.Set(reflect.ValueOf(record))
		return nil
	}
	if field.Kind() == reflect.Interface {
		field.Set(reflect.ValueOf(record))
		return nil
	}
	if field.Kind() == reflect.Pointer {
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		return setRecordField(field.Elem(), record)
	}
	switch field.Kind() {
	case reflect.Struct:
		if field.Type() == timeType {
			return fmt.Errorf("无法把关联结果写入 %s", field.Type())
		}
		return assignRecord(record, field)
	case reflect.Map:
		if field.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("无法把关联结果写入 %s", field.Type())
		}
		if field.IsNil() {
			field.Set(reflect.MakeMap(field.Type()))
		}
		elemType := field.Type().Elem()
		for key, value := range record.Map() {
			kv := reflect.ValueOf(key)
			if !kv.Type().AssignableTo(field.Type().Key()) {
				if !kv.Type().ConvertibleTo(field.Type().Key()) {
					return fmt.Errorf("无法把关联结果写入 %s", field.Type())
				}
				kv = kv.Convert(field.Type().Key())
			}
			var vv reflect.Value
			if value == nil {
				vv = reflect.Zero(elemType)
			} else {
				vv = reflect.ValueOf(value)
				if !vv.Type().AssignableTo(elemType) {
					if !vv.Type().ConvertibleTo(elemType) {
						return fmt.Errorf("无法把关联结果写入 %s", field.Type())
					}
					vv = vv.Convert(elemType)
				}
			}
			field.SetMapIndex(kv, vv)
		}
		return nil
	default:
		return fmt.Errorf("无法把关联结果写入 %s", field.Type())
	}
}
