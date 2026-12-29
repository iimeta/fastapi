package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
)

// 设置JSON对象顶层字段的值, 其余内容按原始字节保留(字段顺序, 大整数精度, 未知字段均不变), 字段不存在时追加
func SetField(data []byte, key string, value any) ([]byte, error) {

	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	dec := json.NewDecoder(bytes.NewReader(data))

	token, err := dec.Token()
	if err != nil {
		return nil, err
	}

	if token != json.Delim('{') {
		return nil, errors.New("json is not an object")
	}

	start := int(dec.InputOffset())
	isEmpty := !dec.More()

	var (
		out  bytes.Buffer
		last int
		has  bool
	)

	// 重复出现的同名字段全部替换, 避免上下游取值不一致
	for dec.More() {

		if token, err = dec.Token(); err != nil {
			return nil, err
		}

		var item json.RawMessage
		if err = dec.Decode(&item); err != nil {
			return nil, err
		}

		if token == key {
			end := int(dec.InputOffset())
			out.Write(data[last : end-len(item)])
			out.Write(raw)
			last = end
			has = true
		}
	}

	if _, err = dec.Token(); err != nil {
		return nil, err
	}

	if !has {

		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}

		out.Write(data[:start])
		out.Write(name)
		out.WriteByte(':')
		out.Write(raw)
		if !isEmpty {
			out.WriteByte(',')
		}
		last = start
	}

	out.Write(data[last:])

	return out.Bytes(), nil
}
