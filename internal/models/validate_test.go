package models

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	valid := func() SignedMessage {
		return NewMessage("c1", "alice", []byte("pub"), []byte("hi"), ContentTypeText, "", false)
	}
	if err := valid().Validate(); err != nil {
		t.Fatalf("message built by NewMessage must be valid: %v", err)
	}

	for name, breakIt := range map[string]func(*SignedMessage){
		"no message id":             func(m *SignedMessage) { m.MessageID = "" },
		"no sender id":              func(m *SignedMessage) { m.SenderID = "" },
		"no chat id":                func(m *SignedMessage) { m.ChatID = "" },
		"chat id too long":          func(m *SignedMessage) { m.ChatID = strings.Repeat("x", MaxChatIDBytes+1) },
		"sender id not UTF-8":       func(m *SignedMessage) { m.SenderID = "\xff" },
		"sub-millisecond timestamp": func(m *SignedMessage) { m.Timestamp = m.Timestamp.Add(time.Nanosecond) },
		"zero timestamp":            func(m *SignedMessage) { m.Timestamp = time.Time{} },
		"malformed seen hash":       func(m *SignedMessage) { m.Seen = &EntryRef{EntryHash: "abc"} },
		"seen outside the signature": func(m *SignedMessage) {
			m.SchemaVersion = SchemaV1
			m.Seen = &EntryRef{EntryHash: GenesisHash}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			breakIt(&m)
			if err := m.Validate(); !errors.Is(err, ErrInvalidMessage) {
				t.Fatalf("want ErrInvalidMessage, got %v", err)
			}
		})
	}
}
