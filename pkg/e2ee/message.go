package e2ee

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"

	"github.com/google/uuid"
)

// messageVersion is the first byte of a sealed message.
const messageVersion = 0x01

// messageADPrefix starts a message's associated data.
const messageADPrefix = "BP-MSG-1"

// MessageRef is what a sealed message is bound to: it opens only for the
// same chat, message and epoch. The epoch's generation is not bound.
type MessageRef struct {
	Chat    uuid.UUID
	Message uuid.UUID
	Epoch   uint64
}

// OpenedMessage is a message opened by [OpenMessage].
type OpenedMessage struct {
	// DeviceKey is the sending device's MLS signature key, which signed
	// it: the caller checks it is a member of the epoch.
	DeviceKey ed25519.PublicKey
	// Content is the content's JSON (body, files...).
	Content []byte
}

// SealMessage seals a message's content (its JSON) with the epoch's read
// key, signed by the sending device. The result: version 0x01, a nonce (12
// bytes), then AES-256-GCM of the device key (32 bytes), its signature of
// the associated data followed by the content (64 bytes) and the content,
// the associated data being "BP-MSG-1", the chat id, the message id and the
// epoch (8 bytes, big-endian).
func SealMessage(readKey []byte, ref MessageRef, device Device, content []byte) ([]byte, error) {
	ad := messageAD(ref)
	signed := append(bytes.Clone(ad), content...)
	payload := make([]byte, 0, ed25519.PublicKeySize+ed25519.SignatureSize+len(content))
	payload = append(payload, device.PublicKey()...)
	payload = append(payload, ed25519.Sign(device.Key, signed)...)
	payload = append(payload, content...)
	sealed, err := seal(readKey, payload, ad)
	if err != nil {
		return nil, err
	}
	return append([]byte{messageVersion}, sealed...), nil
}

// OpenMessage opens a sealed message and checks its signature
// ([ErrOpen]). The caller checks that [OpenedMessage.DeviceKey] is a device
// of the epoch's members.
func OpenMessage(readKey []byte, ref MessageRef, sealed []byte) (OpenedMessage, error) {
	if len(sealed) == 0 || sealed[0] != messageVersion {
		return OpenedMessage{}, ErrOpen
	}
	ad := messageAD(ref)
	payload, err := open(readKey, sealed[1:], ad)
	if err != nil {
		return OpenedMessage{}, err
	}
	if len(payload) < ed25519.PublicKeySize+ed25519.SignatureSize {
		return OpenedMessage{}, ErrOpen
	}
	deviceKey := ed25519.PublicKey(payload[:ed25519.PublicKeySize])
	signature := payload[ed25519.PublicKeySize : ed25519.PublicKeySize+ed25519.SignatureSize]
	content := payload[ed25519.PublicKeySize+ed25519.SignatureSize:]
	if !ed25519.Verify(deviceKey, append(ad, content...), signature) {
		return OpenedMessage{}, ErrOpen
	}
	return OpenedMessage{DeviceKey: bytes.Clone(deviceKey), Content: bytes.Clone(content)}, nil
}

// SealFile encrypts a file with its own key ([NewKey]), carried in the
// message: a nonce (12 bytes), then the ciphertext and its tag.
func SealFile(fileKey, plaintext []byte) ([]byte, error) {
	return seal(fileKey, plaintext, nil)
}

// OpenFile decrypts what [SealFile] made ([ErrOpen]).
func OpenFile(fileKey, sealed []byte) ([]byte, error) {
	return open(fileKey, sealed, nil)
}

// messageAD is a message's associated data.
func messageAD(ref MessageRef) []byte {
	ad := make([]byte, 0, len(messageADPrefix)+16+16+8)
	ad = append(ad, messageADPrefix...)
	ad = append(ad, ref.Chat[:]...)
	ad = append(ad, ref.Message[:]...)
	return binary.BigEndian.AppendUint64(ad, ref.Epoch)
}
