package common

import (
	"bytes"
	"encoding/json"
)

// RewriteJsonStrings 只改写 JSON 中指定的字符串值, 其余内容(字段顺序、数字写法、重复字段等)逐字节保留.
// rewrite 的参数为所在层级(最外层对象为1)、字段名(数组元素为空)和原值, 返回新值和是否改写; 返回改写的数量
func RewriteJsonStrings(data []byte, rewrite func(depth int, key, value string) (string, bool)) ([]byte, int, error) {

	type level struct {
		isObject bool
		isKey    bool // 对象中下一个字符串是字段名
		key      string
	}

	var (
		decoder = json.NewDecoder(bytes.NewReader(data))
		levels  []*level
		result  []byte
		copied  int64
		count   int
	)

	decoder.UseNumber()

	for {

		start := decoder.InputOffset()

		// 最外层的值已经结束
		if start > 0 && len(levels) == 0 {
			break
		}

		token, err := decoder.Token()
		if err != nil {
			return nil, 0, err
		}

		if delim, ok := token.(json.Delim); ok && (delim == '{' || delim == '[') {
			levels = append(levels, &level{isObject: delim == '{', isKey: delim == '{'})
			continue
		} else if ok {
			levels = levels[:len(levels)-1]
		} else if value, ok := token.(string); ok && len(levels) > 0 {

			current := levels[len(levels)-1]

			if current.isKey {
				current.key, current.isKey = value, false
				continue
			}

			if newValue, ok := rewrite(len(levels), current.key, value); ok {

				encoded, err := json.Marshal(newValue)
				if err != nil {
					return nil, 0, err
				}

				end := decoder.InputOffset()
				start += int64(bytes.IndexByte(data[start:end], '"'))

				result = append(append(result, data[copied:start]...), encoded...)
				copied = end
				count++
			}
		}

		if len(levels) > 0 && levels[len(levels)-1].isObject {
			levels[len(levels)-1].isKey = true
		}
	}

	if count == 0 {
		return data, 0, nil
	}

	return append(result, data[copied:]...), count, nil
}
