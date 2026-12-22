// Package service offers a high-level façade over the append-only log: it
// submits pre-signed messages and exposes read/verify/sync/subscribe
// operations. Signing happens client-side (see models.NewMessage and
// crypto.SignMessage) — this service never sees a private key.
package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/broker"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/chatlog"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
)

// MaxTextBytes caps the plaintext size of a text message (64 KiB).
const MaxTextBytes = 64 << 10

// MaxPhotoBytes caps the plaintext size of a photo attachment (10 MiB).
const MaxPhotoBytes = 10 << 20

// MaxVideoBytes caps the plaintext size of a video attachment (50 MiB).
const MaxVideoBytes = 50 << 20

// Messenger is the application-facing service.
type Messenger struct {
	log *chatlog.Log
}

// New returns a Messenger backed by the given log.
func New(log *chatlog.Log) *Messenger {
	return &Messenger{log: log}
}

// ErrContentTooLarge is returned when content exceeds the cap for its kind.
var ErrContentTooLarge = errors.New("content is too large")

// ErrWrongContentType is returned when a message is submitted as a kind its
// content type or encryption does not match.
var ErrWrongContentType = errors.New("unexpected content type")

// SubmitText appends a pre-signed text message, encrypted or not.
//
// Like the other Submit methods it takes a message the caller has already
// signed (see models.NewMessage + crypto.SignMessage); the log re-verifies the
// signature and schema version before accepting it.
func (m *Messenger) SubmitText(msg models.SignedMessage) (models.LogEntry, error) {
	if msg.ContentType != models.ContentTypeText {
		return models.LogEntry{}, fmt.Errorf("%w: want %s, got %q", ErrWrongContentType, models.ContentTypeText, msg.ContentType)
	}
	return m.submit(msg, MaxTextBytes)
}

// SubmitPhoto appends a pre-signed, encrypted photo.
func (m *Messenger) SubmitPhoto(msg models.SignedMessage) (models.LogEntry, error) {
	return m.submitAttachment(msg, "image/", MaxPhotoBytes)
}

// SubmitVideo appends a pre-signed, encrypted video.
func (m *Messenger) SubmitVideo(msg models.SignedMessage) (models.LogEntry, error) {
	return m.submitAttachment(msg, "video/", MaxVideoBytes)
}

func (m *Messenger) submitAttachment(msg models.SignedMessage, typePrefix string, maxPlaintext int) (models.LogEntry, error) {
	if !strings.HasPrefix(msg.ContentType, typePrefix) {
		return models.LogEntry{}, fmt.Errorf("%w: want %s*, got %q", ErrWrongContentType, typePrefix, msg.ContentType)
	}
	if !msg.Encrypted {
		return models.LogEntry{}, fmt.Errorf("%w: attachments must be encrypted", ErrWrongContentType)
	}
	return m.submit(msg, maxPlaintext)
}

func (m *Messenger) submit(msg models.SignedMessage, maxPlaintext int) (models.LogEntry, error) {
	limit := maxPlaintext
	if msg.Encrypted {
		limit += crypto.Overhead
	}
	if len(msg.Content) > limit {
		return models.LogEntry{}, fmt.Errorf("%w: limit is %d bytes", ErrContentTooLarge, maxPlaintext)
	}
	return m.log.Append(msg)
}

// DecryptContent decrypts a message's stored content with the chat's content
// key. It is the client-side counterpart to client-side encryption before
// signing (see crypto.Encrypt).
func (m *Messenger) DecryptContent(msg models.SignedMessage, contentKey []byte) ([]byte, error) {
	if !msg.Encrypted {
		return msg.Content, nil
	}
	return crypto.Decrypt(contentKey, msg.Content)
}

// History returns a page of up to limit messages starting at sequence from.
// Content stays encrypted; clients decrypt with DecryptContent.
func (m *Messenger) History(chatID string, from uint64, limit int) (chatlog.Page, error) {
	return m.log.History(chatID, from, limit)
}

// Tail returns the last limit messages of a chat, in order.
func (m *Messenger) Tail(chatID string, limit int) (chatlog.Page, error) {
	return m.log.Tail(chatID, limit)
}

// Hashes returns up to limit entry hashes starting at sequence from.
func (m *Messenger) Hashes(chatID string, from uint64, limit int) ([]string, error) {
	return m.log.Hashes(chatID, from, limit)
}

// Message returns a single message by its sequence number.
func (m *Messenger) Message(chatID string, sequence uint64) (models.LogEntry, error) {
	return m.log.Entry(chatID, sequence)
}

// ProveInclusion returns a Merkle inclusion proof for a message, letting any
// participant verify it belongs to the chat's history without the full log.
func (m *Messenger) ProveInclusion(chatID string, sequence uint64) (chatlog.InclusionProof, error) {
	return m.log.ProveInclusion(chatID, sequence)
}

// VerifyMessage checks a single message: signature, schema version, entry hash,
// and its chain link to the previous entry.
func (m *Messenger) VerifyMessage(chatID string, sequence uint64) (chatlog.MessageVerification, error) {
	return m.log.VerifyEntry(chatID, sequence)
}

// Verify checks the full integrity of a chat's history.
func (m *Messenger) Verify(chatID string) (chatlog.VerifyResult, error) {
	return m.log.Verify(chatID)
}

// Sync returns the catch-up bundle for a new participant.
func (m *Messenger) Sync(chatID string) (chatlog.SyncBundle, error) {
	return m.log.Sync(chatID)
}

// Subscribe returns a channel of log events (new entries, sealed snapshots)
// across all chats, plus a cancel func the caller must call to stop delivery
// and release the subscription. Callers filter by ChatID themselves.
func (m *Messenger) Subscribe() (<-chan broker.Event, func(), error) {
	return m.log.Subscribe()
}
