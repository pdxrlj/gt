package database

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Record 是查询返回的一行数据：列名 -> 值。
// MySQL 的文本列在驱动层是 []byte，这里统一转成 string，方便直接使用与序列化。
type Record map[string]any

// Records 是多行查询结果。
type Records []Record

// IsEmpty 判断记录是否为空。
func (r Record) IsEmpty() bool { return len(r) == 0 }

// Has 判断列是否存在。
func (r Record) Has(key string) bool {
	_, ok := r[key]
	return ok
}

// Value 返回列的原始值。
func (r Record) Value(key string) any { return r[key] }

// String 返回列的字符串形式，NULL 或不存在时返回空串。
func (r Record) String(key string) string { return toString(r[key]) }

// Int 返回列的 int 形式，无法转换时返回 0。
func (r Record) Int(key string) int { return int(toInt64(r[key])) }

// Int64 返回列的 int64 形式，无法转换时返回 0。
func (r Record) Int64(key string) int64 { return toInt64(r[key]) }

// Float64 返回列的 float64 形式，无法转换时返回 0。
func (r Record) Float64(key string) float64 { return toFloat64(r[key]) }

// Bool 返回列的 bool 形式，无法转换时返回 false。
func (r Record) Bool(key string) bool { return toBool(r[key]) }

// Time 返回列的时间形式，支持 time.Time 与常见日期字符串，无法解析时返回零值。
func (r Record) Time(key string) time.Time {
	switch v := r[key].(type) {
	case nil:
		return time.Time{}
	case time.Time:
		return v
	case []byte:
		return parseTimeString(string(v))
	case string:
		return parseTimeString(v)
	default:
		return time.Time{}
	}
}

// Map 返回浅拷贝后的 map[string]any。
func (r Record) Map() map[string]any {
	out := make(map[string]any, len(r))
	for key, value := range r {
		out[key] = value
	}
	return out
}

func parseTimeString(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

func toString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case time.Time:
		return v.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(v)
	}
}

func toInt64(value any) int64 {
	switch v := value.(type) {
	case nil:
		return 0
	case int:
		return int64(v)
	case int8:
		return int64(v)
	case int16:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case uint:
		return int64(v)
	case uint8:
		return int64(v)
	case uint16:
		return int64(v)
	case uint32:
		return int64(v)
	case uint64:
		return int64(v)
	case float32:
		return int64(v)
	case float64:
		return int64(v)
	case bool:
		if v {
			return 1
		}
		return 0
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	default:
		return 0
	}
}

func toFloat64(value any) float64 {
	switch v := value.(type) {
	case nil:
		return 0
	case float32:
		return float64(v)
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case []byte:
		f, _ := strconv.ParseFloat(strings.TrimSpace(string(v)), 64)
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f
	default:
		return float64(toInt64(value))
	}
}

// recordColumn 按列名取值，精确匹配失败时大小写不敏感兜底。
func recordColumn(record Record, column string) (any, bool) {
	if value, ok := record[column]; ok {
		return value, true
	}
	for key, value := range record {
		if strings.EqualFold(key, column) {
			return value, true
		}
	}
	return nil, false
}

// toRecords 把 GORM 扫描出的 map 归一化为 Record（MySQL 文本列 []byte 统一转 string）。
func toRecords(rows []map[string]any) Records {
	records := make(Records, 0, len(rows))
	for _, row := range rows {
		record := make(Record, len(row))
		for key, value := range row {
			if b, ok := value.([]byte); ok {
				record[key] = string(b)
				continue
			}
			record[key] = value
		}
		records = append(records, record)
	}
	return records
}

// insertIDToInt64 把 RETURNING 返回的主键值转换为 int64。
func insertIDToInt64(value any) (int64, error) {
	switch v := value.(type) {
	case string:
		return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	case []byte:
		return strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64)
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return toInt64(value), nil
	}
	return 0, fmt.Errorf("不支持的主键类型 %T", value)
}

// scanRecord 兼容旧签名，内部由 query.go 使用。
func toBool(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			return b
		}
		return toInt64(v) != 0
	case []byte:
		return toBool(string(v))
	default:
		return toInt64(value) != 0
	}
}
