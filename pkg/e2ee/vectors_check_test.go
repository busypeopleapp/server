package e2ee_test

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"busypeople.tech/server/pkg/e2ee"
)

// checkVector checks one vector, by its kind.
func checkVector(raw json.RawMessage) (string, error) {
	var head vectorHead
	if err := json.Unmarshal(raw, &head); err != nil {
		return "?", err
	}
	var err error
	switch head.Kind {
	case "credential":
		err = checkAs(raw, checkCredential)
	case "key_package":
		err = checkAs(raw, checkKeyPackage)
	case "welcome", "commit":
		err = checkAs(raw, checkGroup)
	case "sealed_message":
		err = checkAs(raw, checkSealedMessage)
	case "sealed_file":
		err = checkAs(raw, checkSealedFile)
	case "backup_chunk":
		err = checkAs(raw, checkBackupChunk)
	case "link_payload":
		err = checkAs(raw, checkLinkPayload)
	case "safety_code":
		err = checkAs(raw, checkSafetyCode)
	default:
		err = fmt.Errorf("unknown kind %q", head.Kind)
	}
	return head.Name, err
}

func checkAs[V any](raw json.RawMessage, check func(V) error) error {
	var v V
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	return check(v)
}

func checkCredential(v credentialVector) error {
	user, err := uuid.Parse(v.UserID)
	if err != nil {
		return err
	}
	if cred := e2ee.DeviceCredential(user, ed25519.PublicKey(v.DeviceKey)); !bytes.Equal(cred, v.Credential) {
		return errors.New("credential: not built from user_id and device_key")
	}
	gotUser, gotKey, err := e2ee.ParseCredential(v.Credential)
	if err != nil || gotUser != user || !bytes.Equal(gotKey, v.DeviceKey) {
		return fmt.Errorf("credential: does not read back: %w", err)
	}
	if pub := ed25519.NewKeyFromSeed(v.SigningKeySecret).Public().(ed25519.PublicKey); !bytes.Equal(pub, v.SigningKey) {
		return errors.New("signing_key: not the public key of signing_key_secret")
	}
	if _, err = e2ee.VerifyCredential(ed25519.PublicKey(v.SigningKey), user, v.Credential, v.Signature); err != nil {
		return fmt.Errorf("signature: %w", err)
	}
	if _, err = e2ee.VerifyCredential(
		ed25519.PublicKey(v.SigningKey),
		uuid.New(),
		v.Credential,
		v.Signature,
	); err == nil {
		return errors.New("another user id is trusted")
	}
	return nil
}

func checkKeyPackage(v keyPackageVector) error {
	user, deviceKey, err := e2ee.ReadKeyPackage(v.KeyPackage)
	if err != nil {
		return err
	}
	if user.String() != v.UserID || !bytes.Equal(deviceKey, v.DeviceKey) {
		return errors.New("key_package: not of user_id and device_key")
	}
	if pub := ed25519.NewKeyFromSeed(v.DeviceKeySecret).Public().(ed25519.PublicKey); !bytes.Equal(pub, v.DeviceKey) {
		return errors.New("device_key: not the public key of device_key_secret")
	}
	checker := e2ee.NewDevice(uuid.New())
	g, err := e2ee.CreateGroup(uuid.New(), checker)
	if err != nil {
		return err
	}
	commit, err := g.Commit(checker, [][]byte{v.KeyPackage}, nil)
	if err != nil {
		return fmt.Errorf("a group made here cannot add it: %w", err)
	}
	if len(commit.Welcome) == 0 {
		return errors.New("no welcome for the device added")
	}
	return nil
}

func checkGroup(v groupVector) error {
	kp := e2ee.KeyPackage{Encoded: v.KeyPackage, Private: e2ee.PrivateKeyPackage{
		InitKey:       v.PrivateKeyPackage.InitPrivateKey,
		EncryptionKey: v.PrivateKeyPackage.HPKEPrivateKey,
		SignatureKey:  v.PrivateKeyPackage.SignaturePrivateKey,
	}}
	g, _, err := e2ee.JoinGroup(v.Welcome, []e2ee.KeyPackage{kp})
	if err != nil {
		return fmt.Errorf("join: %w", err)
	}
	for n, commit := range v.Commits {
		if err = g.Apply(commit); err != nil {
			return fmt.Errorf("commit %d: %w", n, err)
		}
	}
	chat := g.Chat()
	if !bytes.Equal(chat[:], v.GroupID) {
		return fmt.Errorf("group_id: %x, want %x", chat[:], []byte(v.GroupID))
	}
	if g.Epoch() != v.Epoch {
		return fmt.Errorf("epoch: %d, want %d", g.Epoch(), v.Epoch)
	}
	members, err := g.Members()
	if err != nil {
		return err
	}
	if err = sameMembers(members, v.Members); err != nil {
		return err
	}
	readKey, err := g.ReadKey()
	if err != nil {
		return err
	}
	if !bytes.Equal(readKey, v.ReadKey) {
		return errors.New("read_key differs")
	}
	// The state survives a round trip.
	state, err := g.Marshal()
	if err != nil {
		return err
	}
	back, err := e2ee.UnmarshalGroup(state)
	if err != nil {
		return err
	}
	if again, againErr := back.ReadKey(); againErr != nil || !bytes.Equal(again, readKey) {
		return fmt.Errorf("state round trip: %w", againErr)
	}
	return nil
}

func sameMembers(got []e2ee.Member, want []vectorMember) error {
	if len(got) != len(want) {
		return fmt.Errorf("members: %d, want %d", len(got), len(want))
	}
	for i, m := range got {
		w := want[i]
		if m.Leaf != w.Leaf || m.User.String() != w.UserID || !bytes.Equal(m.DeviceKey, w.DeviceKey) {
			return fmt.Errorf("member %d: leaf %d of %s, want leaf %d of %s", i, m.Leaf, m.User, w.Leaf, w.UserID)
		}
	}
	return nil
}

func checkSealedMessage(v sealedMessageVector) error {
	chat, err := uuid.Parse(v.ChatID)
	if err != nil {
		return err
	}
	message, err := uuid.Parse(v.MessageID)
	if err != nil {
		return err
	}
	ref := e2ee.MessageRef{Chat: chat, Message: message, Epoch: v.Epoch}
	opened, err := e2ee.OpenMessage(v.ReadKey, ref, v.Sealed)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	if !bytes.Equal(opened.DeviceKey, v.SenderDeviceKey) {
		return errors.New("not signed by sender_device_key")
	}
	if err = sameJSON(opened.Content, v.Content); err != nil {
		return fmt.Errorf("content: %w", err)
	}
	for what, other := range map[string]e2ee.MessageRef{
		"message id": {Chat: chat, Message: uuid.New(), Epoch: v.Epoch},
		"chat id":    {Chat: uuid.New(), Message: message, Epoch: v.Epoch},
		"epoch":      {Chat: chat, Message: message, Epoch: v.Epoch + 1},
	} {
		if _, openErr := e2ee.OpenMessage(v.ReadKey, other, v.Sealed); !errors.Is(openErr, e2ee.ErrOpen) {
			return fmt.Errorf("opens with another %s", what)
		}
	}
	return nil
}

func checkSealedFile(v sealedFileVector) error {
	plaintext, err := e2ee.OpenFile(v.FileKey, v.Sealed)
	if err != nil {
		return err
	}
	if !bytes.Equal(plaintext, v.Plaintext) {
		return errors.New("plaintext differs")
	}
	return nil
}

func checkBackupChunk(v backupChunkVector) error {
	recovery, err := e2ee.ParseRecoveryText(v.RecoveryText)
	if err != nil || !bytes.Equal(recovery, v.RecoveryKey) {
		return fmt.Errorf("recovery_text: does not read back to recovery_key: %w", err)
	}
	if text := e2ee.RecoveryText(v.RecoveryKey); text != v.RecoveryText {
		return fmt.Errorf("recovery_text: %s, want %s", text, v.RecoveryText)
	}
	if key, openErr := e2ee.OpenChunk(
		v.RecoveryKey,
		v.BackupKeyByRecovery,
	); openErr != nil ||
		!bytes.Equal(key, v.BackupKey) {
		return fmt.Errorf("backup_key_by_recovery: %w", openErr)
	}
	params, err := e2ee.ParsePasswordParams(v.PasswordParams)
	if err != nil {
		return err
	}
	a := v.Argon2id
	if params.MemoryKiB != a.MemoryKiB || params.Iterations != a.Iterations ||
		params.Parallelism != a.Parallelism || !bytes.Equal(params.Salt, a.Salt) {
		return errors.New("password_params: not the argon2id settings")
	}
	passwordKey := e2ee.PasswordKey(v.Password, params)
	if !bytes.Equal(passwordKey, v.PasswordKey) {
		return errors.New("password_key differs")
	}
	if key, openErr := e2ee.OpenChunk(
		passwordKey,
		v.BackupKeyByPassword,
	); openErr != nil ||
		!bytes.Equal(key, v.BackupKey) {
		return fmt.Errorf("backup_key_by_password: %w", openErr)
	}
	chunk, err := e2ee.OpenChunk(v.BackupKey, v.Chunk)
	if err != nil {
		return fmt.Errorf("chunk: %w", err)
	}
	if err = sameJSON(chunk, v.Entries); err != nil {
		return fmt.Errorf("entries: %w", err)
	}
	return checkEntries(chunk)
}

// checkEntries reads the entries into their types, and writes them back to
// the same JSON.
func checkEntries(chunk []byte) error {
	var entries []json.RawMessage
	if err := json.Unmarshal(chunk, &entries); err != nil {
		return err
	}
	for _, raw := range entries {
		var head struct {
			T string `json:"t"`
		}
		if err := json.Unmarshal(raw, &head); err != nil {
			return err
		}
		var typed any
		switch head.T {
		case "identity":
			typed = &e2ee.IdentityEntry{}
		case "epochs":
			typed = &e2ee.EpochsEntry{}
		default:
			return fmt.Errorf("entry %q", head.T)
		}
		if err := json.Unmarshal(raw, typed); err != nil {
			return err
		}
		back, err := json.Marshal(typed)
		if err != nil {
			return err
		}
		if err = sameJSON(back, raw); err != nil {
			return fmt.Errorf("entry %q: %w", head.T, err)
		}
	}
	return nil
}

func checkLinkPayload(v linkPayloadVector) error {
	link, key, err := e2ee.ParseLinkCode(v.Code)
	if err != nil {
		return err
	}
	if link.String() != v.LinkID || !bytes.Equal(key.Bytes(), v.LinkKey) {
		return errors.New("code: does not read back to link_id and link_key")
	}
	if code := e2ee.LinkCode(link, key); code != v.Code {
		return errors.New("code: not written the same")
	}
	if fp := e2ee.Fingerprint(key); fp != v.Fingerprint {
		return fmt.Errorf("fingerprint: %s, want %s", fp, v.Fingerprint)
	}
	secret, err := ecdh.X25519().NewPrivateKey(v.LinkKeySecret)
	if err != nil {
		return err
	}
	if !secret.PublicKey().Equal(key) {
		return errors.New("link_key_secret: not link_key's")
	}
	payload, err := e2ee.OpenLink(secret, v.Sealed)
	if err != nil {
		return err
	}
	if !bytes.Equal(payload, v.Payload) {
		return errors.New("payload differs")
	}
	return nil
}

func checkSafetyCode(v safetyCodeVector) error {
	a, err := uuid.Parse(v.UserA)
	if err != nil {
		return err
	}
	b, err := uuid.Parse(v.UserB)
	if err != nil {
		return err
	}
	if code := e2ee.SafetyCode(a, v.KeyA, b, v.KeyB); code != v.Code {
		return fmt.Errorf("code: %s, want %s", code, v.Code)
	}
	if code := e2ee.SafetyCode(b, v.KeyB, a, v.KeyA); code != v.Code {
		return errors.New("code depends on the order")
	}
	return nil
}

// sameJSON compares two JSON values, keys in any order.
func sameJSON(a, b []byte) error {
	ca, err := canonicalJSON(a)
	if err != nil {
		return err
	}
	cb, err := canonicalJSON(b)
	if err != nil {
		return err
	}
	if !bytes.Equal(ca, cb) {
		return fmt.Errorf("%s, want %s", ca, cb)
	}
	return nil
}

func canonicalJSON(data []byte) ([]byte, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}
