package asynqx

import (
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
)

// Serializer 负责任务 payload 的编解码
type Serializer interface {
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, dst any) error
}

// JSONSerializer 默认 JSON 序列化器
type JSONSerializer struct{}

func (JSONSerializer) Marshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func (JSONSerializer) Unmarshal(data []byte, dst any) error {
	return json.Unmarshal(data, dst)
}

var defaultSerializer Serializer = JSONSerializer{}

// MarshalTask 使用指定 Serializer 创建 asynq.Task
func MarshalTask(taskType string, payload any, serializer Serializer, opts ...asynq.Option) (*asynq.Task, error) {
	s := normalizeSerializer(serializer)

	raw, err := s.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("asynqx: marshal payload for task %q failed: %w", taskType, err)
	}
	return asynq.NewTask(taskType, raw, opts...), nil
}

// MarshalTaskJSON 使用 JSONSerializer 创建 asynq.Task
func MarshalTaskJSON(taskType string, payload any, opts ...asynq.Option) (*asynq.Task, error) {
	return MarshalTask(taskType, payload, JSONSerializer{}, opts...)
}

// UnmarshalTaskPayload 使用指定 Serializer 解析 task payload
func UnmarshalTaskPayload(task *asynq.Task, dst any, serializer Serializer) error {
	if task == nil {
		return ErrNilTask
	}
	s := normalizeSerializer(serializer)
	body, _, _, err := unwrapTaskPayload(task.Payload())
	if err != nil {
		return err
	}
	if err := s.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("asynqx: unmarshal payload for task %q failed: %w", task.Type(), err)
	}
	return nil
}

// UnmarshalTaskPayloadJSON 使用 JSONSerializer 解析 task payload
func UnmarshalTaskPayloadJSON(task *asynq.Task, dst any) error {
	return UnmarshalTaskPayload(task, dst, JSONSerializer{})
}
