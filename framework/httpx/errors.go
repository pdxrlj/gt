package httpx

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"
)

// internalErrorMsg 是未知错误对外的统一文案，原始错误只写进日志的 err 字段。
const internalErrorMsg = "internal error"

// BizError 是业务错误：对外只暴露 Code 与 Msg，原始错误通过 Unwrap 保留给日志。
//
//	handler 返回 *BizError 时，响应为 {"code":Code,"msg":Msg}，不会泄露内部细节。
type BizError struct {
	Code  int
	Msg   string
	cause error
}

// NewError 构造一个不带原始错误的业务错误。
func NewError(code int, msg string) *BizError {
	return &BizError{Code: code, Msg: msg}
}

// Wrap 构造一个携带原始错误的业务错误，原始错误仅用于日志与 errors.Is/As。
func Wrap(err error, code int, msg string) *BizError {
	return &BizError{Code: code, Msg: msg, cause: err}
}

func (e *BizError) Error() string {
	if e == nil {
		return ""
	}
	if e.cause != nil {
		return fmt.Sprintf("%s: %v", e.Msg, e.cause)
	}
	return e.Msg
}

func (e *BizError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// 常用业务错误构造器。
func ErrBadRequest(msg string) *BizError { return NewError(http.StatusBadRequest, msg) }

func ErrUnauthorized(msg string) *BizError { return NewError(http.StatusUnauthorized, msg) }

func ErrForbidden(msg string) *BizError { return NewError(http.StatusForbidden, msg) }

func ErrNotFound(msg string) *BizError { return NewError(http.StatusNotFound, msg) }

func ErrConflict(msg string) *BizError { return NewError(http.StatusConflict, msg) }

func ErrInternal(msg string) *BizError { return NewError(http.StatusInternalServerError, msg) }

// errorEnvelope 把任意错误映射为对外的 code 与 msg。
// 优先级：BizError > echo.HTTPError（框架内部产生，如 404）> 未知错误统一 500。
func errorEnvelope(err error) (int, string) {
	if err == nil {
		return http.StatusOK, ""
	}
	var biz *BizError
	if errors.As(err, &biz) {
		return biz.Code, biz.Msg
	}
	var he *echo.HTTPError
	if errors.As(err, &he) {
		return he.Code, fmt.Sprint(he.Message)
	}
	return http.StatusInternalServerError, internalErrorMsg
}

// errorCode 只取错误对应的业务码，用于日志与链路统计。
func errorCode(err error) int {
	code, _ := errorEnvelope(err)
	return code
}

// isBizError 判断错误链中是否包含业务错误。
func isBizError(err error) bool {
	var biz *BizError
	return errors.As(err, &biz)
}
