package typesafe

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const (
	HeaderImages      = "TypeSafe-Danger-Zone-Images"
	HeaderLongContext = "TypeSafe-Danger-Zone-Long-Context"

	MaxBodySize   = 32 << 20 // 请求体上限, 压缩前后都按此限制
	maxZstdWindow = 8 << 20  // zstd 窗口上限
)

// 请求错误, 由网关直接返回客户端, 不请求上游
type RequestError struct {
	Status  int
	Code    string
	Message string
	Param   string
}

func (e *RequestError) Error() string {
	return e.Message
}

// SystemOne 请求
type Request struct {
	Model       string
	Body        []byte // 解压后的原始请求体
	LongContext string // 长上下文请求头, 原值转发
}

// 解析 SystemOne 请求, 只校验网关必须处理的内容, 其余字段交给上游校验
func ParseRequest(header http.Header, query url.Values, body []byte) (*Request, error) {

	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(header.Get("Content-Type"))), "multipart/") {
		return nil, unsupported(http.StatusUnsupportedMediaType, "multipart/form-data", "Content-Type")
	}

	if v := strings.TrimSpace(header.Get(HeaderImages)); v != "" && !strings.EqualFold(v, "false") {
		return nil, unsupported(http.StatusBadRequest, "images", HeaderImages)
	}

	data, err := DecodeBody(header.Values("Content-Encoding"), body)
	if err != nil {
		return nil, err
	}

	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil || fields == nil {
		return nil, invalid("Request body must be a valid JSON object.", "")
	}

	if assets, ok := fields["assets"]; ok && string(assets) != "null" {
		return nil, unsupported(http.StatusBadRequest, "assets (images)", "assets")
	}

	var questions map[string]json.RawMessage
	if json.Unmarshal(fields["questions"], &questions) == nil {
		for name, question := range questions {
			var fields map[string]json.RawMessage
			var typ string
			if json.Unmarshal(question, &fields) == nil && json.Unmarshal(fields["type"], &typ) == nil && typ == "box" {
				return nil, unsupported(http.StatusBadRequest, "box questions", "questions."+name)
			}
		}
	}

	model, err := resolveModel(fields, query)
	if err != nil {
		return nil, err
	}

	return &Request{Model: model, Body: data, LongContext: header.Get(HeaderLongContext)}, nil
}

// model 可在请求体或 query 中给出, 两处都给时必须一致
func resolveModel(fields map[string]json.RawMessage, query url.Values) (model string, err error) {

	if raw, ok := fields["model"]; ok {
		if err = json.Unmarshal(raw, &model); err != nil || model == "" {
			return "", invalid("'model' must be a non-empty string.", "model")
		}
	}

	for _, v := range query["model"] {
		if model != "" && v != model {
			return "", invalid("'model' in the query string does not match 'model' in the request body.", "model")
		}
		model = v
	}

	if model == "" {
		return "", invalid("Missing required parameter: 'model'.", "model")
	}

	return model, nil
}

// 解压请求体, 只支持一层 gzip、x-gzip 或 zstd, 解压后超过上限立即停止
func DecodeBody(encodings []string, body []byte) ([]byte, error) {

	var codings []string
	for _, encoding := range strings.Split(strings.Join(encodings, ","), ",") {
		if encoding = strings.ToLower(strings.TrimSpace(encoding)); encoding != "" && encoding != "identity" {
			codings = append(codings, encoding)
		}
	}

	if len(body) > MaxBodySize {
		return nil, errTooLarge
	}

	if len(codings) == 0 {
		return body, nil
	}

	if len(codings) > 1 {
		return nil, &RequestError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_content_encoding", Message: "Only a single Content-Encoding is supported.", Param: "Content-Encoding"}
	}

	switch codings[0] {
	case "gzip", "x-gzip":

		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, decodeError(codings[0], err)
		}

		data, err := readAll(&limitedReader{reader: reader, remain: MaxBodySize})
		if err != nil {
			return nil, decodeError(codings[0], err)
		}

		return data, nil

	case "zstd":

		reader, err := zstd.NewReader(bytes.NewReader(body), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxZstdWindow))
		if err != nil {
			return nil, decodeError(codings[0], err)
		}
		defer reader.Close()

		data, err := readAll(&limitedReader{reader: reader, remain: MaxBodySize})
		if err != nil {
			return nil, decodeError(codings[0], err)
		}

		return data, nil
	}

	return nil, &RequestError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_content_encoding", Message: fmt.Sprintf("Unsupported Content-Encoding: %.50s. Supported: gzip, x-gzip, zstd.", codings[0]), Param: "Content-Encoding"}
}

var errTooLarge = &RequestError{Status: http.StatusRequestEntityTooLarge, Code: "request_too_large", Message: "Request body exceeds the 32 MiB limit, before or after decompression."}

// 超过上限时返回 errTooLarge, 而不是像 io.LimitReader 一样截断
type limitedReader struct {
	reader io.Reader
	remain int64
}

func (l *limitedReader) Read(p []byte) (n int, err error) {

	if int64(len(p)) > l.remain+1 {
		p = p[:l.remain+1]
	}

	n, err = l.reader.Read(p)

	if int64(n) > l.remain {
		n, l.remain = int(l.remain), 0
		return n, errTooLarge
	}

	l.remain -= int64(n)

	return n, err
}

func readAll(reader io.Reader) ([]byte, error) {

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(reader); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func decodeError(encoding string, err error) error {

	var requestError *RequestError
	if errors.As(err, &requestError) {
		return requestError
	}

	return &RequestError{Status: http.StatusBadRequest, Code: "invalid_content_encoding", Message: fmt.Sprintf("Failed to decompress the request body as %s.", encoding), Param: "Content-Encoding"}
}

func invalid(message, param string) error {
	return &RequestError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message, Param: param}
}

func unsupported(status int, feature, param string) error {
	return &RequestError{Status: status, Code: "unsupported_feature", Message: fmt.Sprintf("Not supported by this gateway yet: %s. Only JSON requests with noul, choice and score questions are supported.", feature), Param: param}
}
