package asynqx

import (
	"context"
	"testing"

	"github.com/hibiken/asynq"
)

type testPayload struct {
	UserID int    `json:"user_id"`
	Email  string `json:"email"`
}

func TestMarshalAndUnmarshalTaskJSON(t *testing.T) {
	task, err := MarshalTaskJSON("mail:send", testPayload{
		UserID: 7,
		Email:  "a@example.com",
	})
	if err != nil {
		t.Fatalf("MarshalTaskJSON returned error: %v", err)
	}

	var got testPayload
	if err := UnmarshalTaskPayloadJSON(task, &got); err != nil {
		t.Fatalf("UnmarshalTaskPayloadJSON returned error: %v", err)
	}
	if got.UserID != 7 || got.Email != "a@example.com" {
		t.Fatalf("decoded payload = %+v", got)
	}
}

func TestMarshalTaskNilSerializerFallsBackToJSON(t *testing.T) {
	task, err := MarshalTask("mail:send", testPayload{UserID: 9}, nil)
	if err != nil {
		t.Fatalf("MarshalTask returned error: %v", err)
	}

	var got testPayload
	if err := UnmarshalTaskPayload(task, &got, nil); err != nil {
		t.Fatalf("UnmarshalTaskPayload returned error: %v", err)
	}
	if got.UserID != 9 {
		t.Fatalf("got.UserID = %d, want 9", got.UserID)
	}
}

func TestUnmarshalTaskPayloadNilTask(t *testing.T) {
	var got testPayload
	if err := UnmarshalTaskPayload(nil, &got, JSONSerializer{}); err != ErrNilTask {
		t.Fatalf("err = %v, want ErrNilTask", err)
	}
}

func TestUnmarshalTaskPayloadSupportsEnvelope(t *testing.T) {
	raw, err := wrapTaskPayload(context.Background(), []byte(`{"user_id":11,"email":"c@example.com"}`))
	if err != nil {
		t.Fatalf("wrapTaskPayload returned error: %v", err)
	}

	task := marshalRawTask("mail:send", raw)
	var got testPayload
	if err := UnmarshalTaskPayloadJSON(task, &got); err != nil {
		t.Fatalf("UnmarshalTaskPayloadJSON returned error: %v", err)
	}
	if got.UserID != 11 || got.Email != "c@example.com" {
		t.Fatalf("decoded payload = %+v", got)
	}
}

func TestUnmarshalTaskPayloadSupportsPlainPayload(t *testing.T) {
	task := marshalRawTask("mail:send", []byte(`{"user_id":13,"email":"plain@example.com"}`))
	var got testPayload
	if err := UnmarshalTaskPayloadJSON(task, &got); err != nil {
		t.Fatalf("UnmarshalTaskPayloadJSON returned error: %v", err)
	}
	if got.UserID != 13 || got.Email != "plain@example.com" {
		t.Fatalf("decoded payload = %+v", got)
	}
}

func marshalRawTask(taskType string, payload []byte) *asynq.Task {
	return asynq.NewTask(taskType, payload)
}
