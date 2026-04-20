package asynqx

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

const (
	taskEnvelopeMagic   = "asynqx-envelope"
	taskEnvelopeVersion = 1
)

type taskEnvelope struct {
	Magic   string           `json:"_asynqx"`
	Version int              `json:"version"`
	Meta    taskEnvelopeMeta `json:"meta,omitempty"`
	Body    []byte           `json:"body"`
}

type taskEnvelopeMeta struct {
	TaskRef     *TaskRef          `json:"task_ref,omitempty"`
	Propagation map[string]string `json:"propagation,omitempty"`
}

func wrapTaskPayload(ctx context.Context, body []byte) ([]byte, error) {
	envelope := taskEnvelope{
		Magic:   taskEnvelopeMagic,
		Version: taskEnvelopeVersion,
		Body:    body,
	}
	if ref, ok := TaskRefFromContext(ctx); ok {
		refCopy := ref
		envelope.Meta.TaskRef = &refCopy
	}

	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if len(carrier) > 0 {
		envelope.Meta.Propagation = make(map[string]string, len(carrier))
		for key, value := range carrier {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			envelope.Meta.Propagation[key] = value
		}
	}

	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("asynqx: marshal task envelope failed: %w", err)
	}
	return raw, nil
}

func unwrapTaskPayload(raw []byte) ([]byte, taskEnvelopeMeta, bool, error) {
	var probe struct {
		Magic string `json:"_asynqx"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return raw, taskEnvelopeMeta{}, false, nil
	}
	if probe.Magic != taskEnvelopeMagic {
		return raw, taskEnvelopeMeta{}, false, nil
	}

	var envelope taskEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, taskEnvelopeMeta{}, true, fmt.Errorf("asynqx: unmarshal task envelope failed: %w", err)
	}
	if envelope.Version != taskEnvelopeVersion {
		return nil, taskEnvelopeMeta{}, true, fmt.Errorf(
			"asynqx: unsupported task envelope version %d",
			envelope.Version,
		)
	}
	return envelope.Body, envelope.Meta, true, nil
}

func restoreEnvelopeContext(ctx context.Context, meta taskEnvelopeMeta) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(meta.Propagation) > 0 {
		ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(meta.Propagation))
	}
	if meta.TaskRef != nil {
		ctx = WithTaskRef(ctx, *meta.TaskRef)
	}
	return ctx
}
