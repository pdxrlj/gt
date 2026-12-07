package httpx

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

// Validator 实现 echo.Validator，支持在 validate 标签中自定义错误信息：
// validate:"required|参数不能为空,min=1|最小值为1,max=100|最大值为100"
type Validator struct {
	validate *validator.Validate
}

func NewValidator() *Validator {
	return &Validator{validate: validator.New()}
}

// Validate 校验请求参数，错误信息由 validate 标签中的 message 配置决定。
func (c *Context) Validate(i any) error {
	return c.Context.Validate(i)
}

func (v *Validator) Validate(i any) error {
	var messages []string
	v.validateValue(reflect.ValueOf(i), &messages)
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(messages, "; "))
}

func (v *Validator) validateValue(rv reflect.Value, messages *[]string) {
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}

	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		if field.PkgPath != "" {
			continue
		}
		value := rv.Field(i)
		rules, customMessages := parseValidateTag(field.Tag.Get("validate"))
		if rules != "" {
			if err := v.validate.Var(value.Interface(), rules); err != nil {
				*messages = append(*messages, fieldMessages(field, err, customMessages)...)
			}
		}
		v.validateValue(value, messages)
	}
}

// parseValidateTag 拆分规则与自定义错误信息，格式为 "规则|错误信息,规则|错误信息"，例如：
// "required|参数不能为空,min=1|最小值为1" -> ("required,min=1", {required: 参数不能为空, min: 最小值为1})
func parseValidateTag(tag string) (string, map[string]string) {
	if tag == "" {
		return "", nil
	}

	rules := make([]string, 0, 4)
	messages := make(map[string]string)
	for _, item := range strings.Split(tag, ",") {
		rule, msg, hasMsg := strings.Cut(strings.TrimSpace(item), "|")
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}
		rules = append(rules, rule)
		if hasMsg && strings.TrimSpace(msg) != "" {
			name, _, _ := strings.Cut(rule, "=")
			messages[strings.TrimSpace(name)] = strings.TrimSpace(msg)
		}
	}
	return strings.Join(rules, ","), messages
}

func fieldMessages(field reflect.StructField, err error, customMessages map[string]string) []string {
	fieldErrors, ok := err.(validator.ValidationErrors)
	if !ok {
		return []string{fmt.Sprintf("%s: %s", fieldName(field), err.Error())}
	}

	name := fieldName(field)
	messages := make([]string, 0, len(fieldErrors))
	for _, fieldError := range fieldErrors {
		msg := customMessages[fieldError.Tag()]
		if msg == "" {
			msg = fmt.Sprintf("校验失败(%s)", fieldError.Tag())
		}
		messages = append(messages, fmt.Sprintf("%s: %s", name, msg))
	}
	return messages
}

func fieldName(field reflect.StructField) string {
	if name := strings.Split(field.Tag.Get("json"), ",")[0]; name != "" && name != "-" {
		return name
	}
	return field.Name
}
