package e2ee_test

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"

	"busypeople.tech/server/pkg/e2ee"
)

// updateVectors writes testdata/go.json:
//
//	go test -run TestGoVectors -update-vectors
var updateVectors = flag.Bool("update-vectors", false, "write testdata/go.json")

// TestWebVectors checks the vectors the web's code made (testdata/web.json,
// copied from the web's packages/lib/src/e2ee/vectors).
func TestWebVectors(t *testing.T) {
	checkFile(t, "testdata/web.json")
}

// TestGoVectors makes the vectors and checks them; with -update-vectors, it
// writes them to testdata/go.json, which the web checks. Then it checks the
// testdata/go.json there is: the code still reads what it wrote.
func TestGoVectors(t *testing.T) {
	f, err := generateVectors()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, raw := range f.Vectors {
		name, checkErr := checkVector(raw)
		if checkErr != nil {
			t.Errorf("%s: %v", name, checkErr)
		}
		var head vectorHead
		_ = json.Unmarshal(raw, &head)
		kinds[head.Kind] = true
	}
	for _, kind := range []string{
		"credential", "key_package", "welcome", "commit", "sealed_message",
		"sealed_file", "backup_chunk", "link_payload", "safety_code",
	} {
		if !kinds[kind] {
			t.Errorf("no %s vector", kind)
		}
	}
	if *updateVectors && !t.Failed() {
		out, marshalErr := json.MarshalIndent(f, "", "  ")
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if err = os.WriteFile("testdata/go.json", append(out, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checkFile(t, "testdata/go.json")
}

// checkFile checks every vector of a file; a failure names its vector.
func checkFile(t *testing.T, path string) {
	t.Helper()
	f, err := readVectors(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	names := map[string]bool{}
	for _, raw := range f.Vectors {
		name, checkErr := checkVector(raw)
		if names[name] {
			t.Errorf("%s: %s is not unique", path, name)
		}
		names[name] = true
		if checkErr != nil {
			t.Errorf("%s: %s: %v", path, name, checkErr)
		}
	}
	if len(names) == 0 {
		t.Errorf("%s: no vectors", path)
	}
}

// generateVectors makes one vector of every kind, with new random keys.
func generateVectors() (vectorFile, error) {
	f := vectorFile{Format: vectorsFormat, Generator: "server@" + e2ee.Version, Suite: vectorsSuite}
	makers := []func() (any, error){
		makeCredential, makeKeyPackage, makeSealedMessage, makeSealedFile,
		makeBackupChunk, makeLinkPayload, makeSafetyCode,
	}
	var vectors []any
	for _, maker := range makers {
		v, err := maker()
		if err != nil {
			return f, err
		}
		vectors = append(vectors, v)
	}
	groups, err := makeGroups()
	if err != nil {
		return f, err
	}
	for _, v := range append(vectors, groups...) {
		raw, marshalErr := json.Marshal(v)
		if marshalErr != nil {
			return f, marshalErr
		}
		f.Vectors = append(f.Vectors, raw)
	}
	return f, nil
}

func makeCredential() (any, error) {
	signingKey, signingSecret, _ := ed25519.GenerateKey(nil)
	device := e2ee.NewDevice(uuid.New())
	cred := device.Credential()
	return credentialVector{
		Kind:             "credential",
		Name:             "credential/device",
		UserID:           device.User.String(),
		SigningKey:       b64(signingKey),
		SigningKeySecret: signingSecret.Seed(),
		DeviceKey:        b64(device.PublicKey()),
		Credential:       cred,
		Signature:        e2ee.SignCredential(signingSecret, cred),
	}, nil
}

func makeKeyPackage() (any, error) {
	device := e2ee.NewDevice(uuid.New())
	kp, err := e2ee.NewKeyPackage(device)
	if err != nil {
		return nil, err
	}
	return keyPackageVector{
		Kind:            "key_package",
		Name:            "key_package/device",
		UserID:          device.User.String(),
		DeviceKey:       b64(device.PublicKey()),
		DeviceKeySecret: device.Key.Seed(),
		KeyPackage:      kp.Encoded,
	}, nil
}

// makeGroups makes the welcome and commit vectors: a creator adds the
// joining device (welcome/join), then a third device (commit/add), then
// removes it (commit/remove). The joining device's view is checked against
// the creator's.
func makeGroups() ([]any, error) {
	chat := uuid.New()
	creator, joiner, third := e2ee.NewDevice(uuid.New()), e2ee.NewDevice(uuid.New()), e2ee.NewDevice(uuid.New())
	g, err := e2ee.CreateGroup(chat, creator)
	if err != nil {
		return nil, err
	}
	joinerKP, err := e2ee.NewKeyPackage(joiner)
	if err != nil {
		return nil, err
	}
	thirdKP, err := e2ee.NewKeyPackage(third)
	if err != nil {
		return nil, err
	}
	welcome, err := g.Commit(creator, [][]byte{joinerKP.Encoded}, nil)
	if err != nil {
		return nil, err
	}
	base := groupVector{
		KeyPackage: joinerKP.Encoded,
		PrivateKeyPackage: vectorPrivateKeyPackage{
			InitPrivateKey:      joinerKP.Private.InitKey,
			HPKEPrivateKey:      joinerKP.Private.EncryptionKey,
			SignaturePrivateKey: joinerKP.Private.SignatureKey,
		},
		Welcome: welcome.Welcome,
		Commits: []b64{},
		GroupID: chat[:],
	}
	var out []any
	snapshot := func(kind, name string) error {
		v := base
		v.vectorHead = vectorHead{Kind: kind, Name: name}
		v.Commits = append([]b64{}, base.Commits...)
		v.Epoch = g.Epoch()
		members, membersErr := g.Members()
		if membersErr != nil {
			return membersErr
		}
		for _, m := range members {
			v.Members = append(
				v.Members,
				vectorMember{Leaf: m.Leaf, UserID: m.User.String(), DeviceKey: b64(m.DeviceKey)},
			)
		}
		readKey, readErr := g.ReadKey()
		if readErr != nil {
			return readErr
		}
		v.ReadKey = readKey
		out = append(out, v)
		return nil
	}
	if err = snapshot("welcome", "welcome/join"); err != nil {
		return nil, err
	}
	added, err := g.Commit(creator, [][]byte{thirdKP.Encoded}, nil)
	if err != nil {
		return nil, err
	}
	base.Commits = append(base.Commits, added.Commit)
	if err = snapshot("commit", "commit/add"); err != nil {
		return nil, err
	}
	members, err := g.Members()
	if err != nil {
		return nil, err
	}
	leaf := -1
	for _, m := range members {
		if m.User == third.User {
			leaf = m.Leaf
		}
	}
	removed, err := g.Commit(creator, nil, []int{leaf})
	if err != nil {
		return nil, err
	}
	base.Commits = append(base.Commits, removed.Commit)
	if err = snapshot("commit", "commit/remove"); err != nil {
		return nil, err
	}
	return out, nil
}

func makeSealedMessage() (any, error) {
	sender := e2ee.NewDevice(uuid.New())
	readKey := e2ee.NewKey()
	ref := e2ee.MessageRef{Chat: uuid.New(), Message: uuid.New(), Epoch: 7}
	content, err := json.Marshal(map[string]any{
		"body": fmt.Sprintf("Hello <@%s>, here is the plan: **ship it** ✓", sender.User),
		"files": []map[string]any{{
			"id": uuid.NewString(), "key": "SzlhEgI6lfusW8HSOqkbGJUkWmQqQyZMMqu9S2Pp/SE=",
			"mimeType": "image/png", "name": "plan.png", "size": 1234, "width": 640, "height": 480,
		}},
	})
	if err != nil {
		return nil, err
	}
	sealed, err := e2ee.SealMessage(readKey, ref, sender, content)
	if err != nil {
		return nil, err
	}
	return sealedMessageVector{
		Kind:            "sealed_message",
		Name:            "sealed_message/with_file",
		ChatID:          ref.Chat.String(),
		MessageID:       ref.Message.String(),
		Epoch:           ref.Epoch,
		ReadKey:         readKey,
		SenderUserID:    sender.User.String(),
		SenderDeviceKey: b64(sender.PublicKey()),
		Content:         content,
		Sealed:          sealed,
	}, nil
}

func makeSealedFile() (any, error) {
	key := e2ee.NewKey()
	plaintext := []byte("A file of a private chat, sealed by the server's pkg/e2ee. ✓\n")
	sealed, err := e2ee.SealFile(key, plaintext)
	if err != nil {
		return nil, err
	}
	return sealedFileVector{
		Kind:      "sealed_file",
		Name:      "sealed_file/text",
		FileKey:   key,
		Plaintext: plaintext,
		Sealed:    sealed,
	}, nil
}

func makeBackupChunk() (any, error) {
	backupKey, recoveryKey := e2ee.NewKey(), e2ee.NewKey()
	params := e2ee.PasswordParams{MemoryKiB: 256, Iterations: 2, Parallelism: 1, Salt: randomBytes(16)}
	password := "correct horse battery staple ✓"
	passwordKey := e2ee.PasswordKey(password, params)
	_, signingSecret, _ := ed25519.GenerateKey(nil)
	member := func() []e2ee.BackupMember {
		d := e2ee.NewDevice(uuid.New())
		return []e2ee.BackupMember{{DeviceKey: e2ee.Bytes(d.PublicKey()), UserID: d.User.String()}}
	}
	entries, err := json.Marshal([]any{
		e2ee.IdentityEntry{T: "identity", SecretKey: e2ee.Bytes(signingSecret.Seed()), Version: 2},
		e2ee.EpochsEntry{T: "epochs", Chat: uuid.NewString(), Epochs: map[string]e2ee.BackupEpoch{
			"1":   {Key: e2ee.Bytes(e2ee.NewKey()), Members: member()},
			"2:3": {Key: e2ee.Bytes(e2ee.NewKey()), Members: member()},
		}},
	})
	if err != nil {
		return nil, err
	}
	chunk, err := e2ee.SealChunk(backupKey, entries)
	if err != nil {
		return nil, err
	}
	byRecovery, err := e2ee.SealChunk(recoveryKey, backupKey)
	if err != nil {
		return nil, err
	}
	byPassword, err := e2ee.SealChunk(passwordKey, backupKey)
	if err != nil {
		return nil, err
	}
	return backupChunkVector{
		Kind:                "backup_chunk",
		Name:                "backup_chunk/identity_and_epochs",
		BackupKey:           backupKey,
		Chunk:               chunk,
		Entries:             entries,
		RecoveryKey:         recoveryKey,
		RecoveryText:        e2ee.RecoveryText(recoveryKey),
		BackupKeyByRecovery: byRecovery,
		Password:            password,
		Argon2id: argon2idSettings{
			MemoryKiB: params.MemoryKiB, Iterations: params.Iterations,
			Parallelism: params.Parallelism, Salt: params.Salt,
		},
		PasswordParams:      params.Encode(),
		PasswordKey:         passwordKey,
		BackupKeyByPassword: byPassword,
	}, nil
}

func makeLinkPayload() (any, error) {
	secret, err := ecdh.X25519().GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	link := uuid.New()
	_, signingSecret, _ := ed25519.GenerateKey(nil)
	payload := signingSecret.Seed()
	sealed, err := e2ee.SealLink(secret.PublicKey(), payload)
	if err != nil {
		return nil, err
	}
	return linkPayloadVector{
		Kind:          "link_payload",
		Name:          "link_payload/signing_key",
		LinkID:        link.String(),
		LinkKey:       secret.PublicKey().Bytes(),
		LinkKeySecret: secret.Bytes(),
		Code:          e2ee.LinkCode(link, secret.PublicKey()),
		Fingerprint:   e2ee.Fingerprint(secret.PublicKey()),
		Payload:       payload,
		Sealed:        sealed,
	}, nil
}

func makeSafetyCode() (any, error) {
	a, b := uuid.New(), uuid.New()
	keyA, _, _ := ed25519.GenerateKey(nil)
	keyB, _, _ := ed25519.GenerateKey(nil)
	return safetyCodeVector{
		Kind:  "safety_code",
		Name:  "safety_code/two_users",
		UserA: a.String(),
		KeyA:  b64(keyA),
		UserB: b.String(),
		KeyB:  b64(keyB),
		Code:  e2ee.SafetyCode(a, keyA, b, keyB),
	}, nil
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
