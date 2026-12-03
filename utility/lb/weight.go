package lb

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/iimeta/fastapi/v2/internal/model"
)

var (
	// 模型代理权重挑选锁
	modelAgentMutex sync.Mutex

	// 密钥权重挑选锁
	keyMutex sync.Mutex

	// 全 0 权重时的轮转序号
	zeroWeightSeq uint64
)

type Weight struct {
	ModelAgents []*model.ModelAgent
	Keys        []*model.Key
}

func NewModelAgentWeight(modelAgents []*model.ModelAgent) *Weight {
	return &Weight{
		ModelAgents: modelAgents,
	}
}

func NewKeyWeight(keys []*model.Key) *Weight {
	return &Weight{
		Keys: keys,
	}
}

// 过滤本次请求已失败的模型代理, 返回剩余候选集.
// reset 为 true 表示候选已全部失败, 此时返回完整候选集.
func FilterModelAgents(modelAgents []*model.ModelAgent, errorModelAgentIds []string) (candidates []*model.ModelAgent, reset bool) {

	if len(modelAgents) <= 1 || len(errorModelAgentIds) == 0 {
		return modelAgents, false
	}

	filtered := make([]*model.ModelAgent, 0, len(modelAgents))
	for _, modelAgent := range modelAgents {
		if !slices.Contains(errorModelAgentIds, modelAgent.Id) {
			filtered = append(filtered, modelAgent)
		}
	}

	if len(filtered) == 0 {
		return modelAgents, true
	}

	return filtered, false
}

// 过滤本次请求已失败的模型代理后按权重挑选.
// reset 为 true 表示候选已全部失败, 调用方应清空本次请求的失败记录.
func PickModelAgentFrom(modelAgents []*model.ModelAgent, errorModelAgentIds []string) (selected *model.ModelAgent, reset bool) {

	candidates, reset := FilterModelAgents(modelAgents, errorModelAgentIds)

	return NewModelAgentWeight(candidates).PickModelAgent(), reset
}

func (w *Weight) PickModelAgent() *model.ModelAgent {

	if len(w.ModelAgents) == 0 {
		return nil
	}

	// 从正权重代理中挑选, 没有正权重代理时使用全部代理
	candidates := make([]*model.ModelAgent, 0, len(w.ModelAgents))
	for _, modelAgent := range w.ModelAgents {
		if modelAgent.Weight > 0 {
			candidates = append(candidates, modelAgent)
		}
	}

	if len(candidates) == 0 {
		candidates = w.ModelAgents
	}

	if len(candidates) == 1 {
		return candidates[0]
	}

	modelAgentMutex.Lock()
	defer modelAgentMutex.Unlock()

	totalWeight := 0
	for _, modelAgent := range candidates {
		totalWeight += modelAgent.Weight
	}

	// 权重全为 0 时轮转挑选
	if totalWeight == 0 {
		return candidates[int(atomic.AddUint64(&zeroWeightSeq, 1)-1)%len(candidates)]
	}

	selected := candidates[0]
	for _, modelAgent := range candidates {

		modelAgent.CurrentWeight += modelAgent.Weight

		if modelAgent.CurrentWeight > selected.CurrentWeight {
			selected = modelAgent
		}
	}

	selected.CurrentWeight -= totalWeight

	return selected
}

func (w *Weight) PickKey() *model.Key {

	if len(w.Keys) == 0 {
		return nil
	}

	if len(w.Keys) == 1 {
		return w.Keys[0]
	}

	keyMutex.Lock()
	defer keyMutex.Unlock()

	totalWeight := 0
	selected := w.Keys[0]

	for i := range w.Keys {

		key := w.Keys[i]
		totalWeight += key.Weight
		key.CurrentWeight += key.Weight

		if key.CurrentWeight > selected.CurrentWeight {
			selected = key
		}
	}

	selected.CurrentWeight -= totalWeight

	return selected
}
