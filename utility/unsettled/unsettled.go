// Package unsettled 把重试后仍未扣成功的账写入本地文件, 供人工核对补扣. 此时 Redis 或 MongoDB 不可用, 不能依赖它们
package unsettled

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const FileName = "unsettled_spend.jsonl"

var mu sync.Mutex

// 追加一行JSON并落盘
func Append(dir string, record any) error {

	data, err := json.Marshal(record)
	if err != nil {
		return err
	}

	mu.Lock()
	defer mu.Unlock()

	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	file, err := os.OpenFile(filepath.Join(dir, FileName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}

	if _, err = file.Write(append(data, '\n')); err == nil {
		err = file.Sync()
	}

	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	return err
}
