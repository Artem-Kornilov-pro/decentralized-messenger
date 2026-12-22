package chatlog

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/merkle"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

// interopFile is shared with web/src/crypto/verify.test.ts: the browser must
// accept exactly what this package produces.
const interopFile = "../../web/src/crypto/testdata/interop.json"

var updateInterop = flag.Bool("update-interop", false, "rewrite "+interopFile)

type interopVectors struct {
	Entries []models.LogEntry `json:"entries"`
	Merkle  interopMerkle     `json:"merkle"`
}

type interopMerkle struct {
	Leaves []string             `json:"leaves"`
	Root   string               `json:"root"`
	Proofs [][]merkle.ProofNode `json:"proofs"`
}

func TestInteropVectors(t *testing.T) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	pub := priv.Public().(ed25519.PublicKey)

	lg := New(storage.NewInMemoryStorage())
	var got interopVectors
	for i, m := range []models.SignedMessage{
		// Version 1 is no longer produced, but stored chats are full of it.
		{SchemaVersion: models.SchemaV1, SenderID: "alice", Content: []byte("hello"), ContentType: models.ContentTypeText},
		{SchemaVersion: models.SchemaV1, SenderID: `Боб <b>&"\` + "\u2028", Content: []byte("привет 👋"), ContentType: models.ContentTypeText},
		{SchemaVersion: models.SchemaV1, SenderID: "alice", Content: []byte{0, 1, 2, 0xff}, ContentType: "image/png", Filename: "кот & <пёс>.png", Encrypted: true},
		{SchemaVersion: models.SchemaV2, SenderID: "bob", Content: []byte("seen nothing"), ContentType: models.ContentTypeText},
		{SchemaVersion: models.SchemaV2, SenderID: "bob", Content: []byte("seen #2"), ContentType: models.ContentTypeText, Seen: &models.EntryRef{Sequence: 2}},
	} {
		if m.Seen != nil {
			m.Seen.EntryHash = got.Entries[m.Seen.Sequence].EntryHash
		}
		m.MessageID = fmt.Sprintf("message-%d", i)
		m.ChatID = "демо/chat"
		m.PublicKey = pub
		m.Timestamp = time.UnixMilli(1_767_323_045_000 + int64(i)*120).UTC()
		entry, err := lg.Append(crypto.SignMessage(m, priv))
		if err != nil {
			t.Fatal(err)
		}
		got.Entries = append(got.Entries, entry)
	}

	for i := 0; i < 5; i++ { // an odd count exercises the duplicated last node
		got.Merkle.Leaves = append(got.Merkle.Leaves, fmt.Sprintf("%064x", i))
	}
	got.Merkle.Root = merkle.Root(got.Merkle.Leaves)
	for i := range got.Merkle.Leaves {
		proof, _ := merkle.Proof(got.Merkle.Leaves, i)
		got.Merkle.Proofs = append(got.Merkle.Proofs, proof)
	}

	encoded, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if *updateInterop {
		if err := os.WriteFile(interopFile, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(interopFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encoded, want) {
		t.Fatal("the signing, hashing or Merkle format changed: clients and stored chats would no longer verify")
	}
}
