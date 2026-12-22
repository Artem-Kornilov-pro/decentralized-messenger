package models

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// Limits on message metadata, in bytes.
const (
	MaxChatIDBytes      = 200
	MaxMessageIDBytes   = 128
	MaxSenderIDBytes    = 128
	MaxContentTypeBytes = 128
	MaxFilenameBytes    = 1024
)

// ErrInvalidMessage is returned when a message is malformed regardless of its
// signature.
var ErrInvalidMessage = errors.New("invalid message")

// Validate checks the parts of a message a signature says nothing about: that
// identifiers are present and bounded, and that the timestamp survives storage.
func (m SignedMessage) Validate() error {
	for _, f := range []struct {
		name, value string
		max         int
		required    bool
	}{
		{"chat_id", m.ChatID, MaxChatIDBytes, true},
		{"message_id", m.MessageID, MaxMessageIDBytes, true},
		{"sender_id", m.SenderID, MaxSenderIDBytes, true},
		{"content_type", m.ContentType, MaxContentTypeBytes, false},
		{"filename", m.Filename, MaxFilenameBytes, false},
	} {
		switch {
		case f.required && f.value == "":
			return fmt.Errorf("%w: %s is required", ErrInvalidMessage, f.name)
		case len(f.value) > f.max:
			return fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalidMessage, f.name, f.max)
		case !utf8.ValidString(f.value):
			return fmt.Errorf("%w: %s is not valid UTF-8", ErrInvalidMessage, f.name)
		}
	}

	// Storage keeps milliseconds. A finer timestamp would be signed and hashed
	// at full precision but read back truncated, so the entry — and with it the
	// whole chat — would never verify again.
	if !m.Timestamp.Equal(m.Timestamp.Truncate(time.Millisecond)) {
		return fmt.Errorf("%w: timestamp must have millisecond precision", ErrInvalidMessage)
	}
	if y := m.Timestamp.UTC().Year(); y < 1970 || y > 9999 {
		return fmt.Errorf("%w: timestamp is out of range", ErrInvalidMessage)
	}
	return nil
}
