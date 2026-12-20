package e2ee

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/thomas-vilte/mls-go/ciphersuite"
	"github.com/thomas-vilte/mls-go/framing"
	"github.com/thomas-vilte/mls-go/group"
	"github.com/thomas-vilte/mls-go/keypackages"
)

// ReadKeyLabel is the MLS exporter label of an epoch's read key.
const ReadKeyLabel = "busypeople chat read key"

// Group is a chat's MLS group, as a device holds it. It is not safe for
// concurrent use.
type Group struct {
	g *group.Group
}

// Member is a device of a group: its leaf, its user and its MLS signature
// key.
type Member struct {
	Leaf      int
	User      uuid.UUID
	DeviceKey ed25519.PublicKey
}

// Commit is what [Group.Commit] made: the commit for the other members, and
// the welcome for the devices added (none when none was).
type Commit struct {
	Commit  []byte
	Welcome []byte
}

// CreateGroup creates a chat's group with the device alone in it. Its id is
// the chat id's 16 bytes.
func CreateGroup(chat uuid.UUID, device Device) (*Group, error) {
	kp, err := NewKeyPackage(device)
	if err != nil {
		return nil, err
	}
	decoded, err := decodeKeyPackage(kp.Encoded)
	if err != nil {
		return nil, err
	}
	priv, err := kp.Private.privateKeys()
	if err != nil {
		return nil, err
	}
	g, err := group.NewGroup(group.NewGroupID(chat[:]), CipherSuite, decoded, priv)
	if err != nil {
		return nil, fmt.Errorf("e2ee: creating the group: %w", err)
	}
	return &Group{g: g}, nil
}

// JoinGroup joins a group from a welcome (an MLS message, its ratchet tree
// in its extension) with whichever of the device's key packages it was made
// for, tried newest (last) first. It returns the group and the index of the
// key package used, to forget it unless it is the last resort one
// ([ErrNoKeyPackage], [ErrForeignLeaf]).
func JoinGroup(welcome []byte, packages []KeyPackage) (*Group, int, error) {
	msg, err := framing.UnmarshalMLSMessage(welcome)
	if err != nil || msg.Welcome == nil {
		return nil, 0, ErrNotMLS
	}
	w, err := group.UnmarshalWelcome(msg.Welcome)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrNotMLS, err)
	}
	for i, kp := range slices.Backward(packages) {
		g, ok := joinWith(w, kp)
		if !ok {
			continue
		}
		if _, err = g.Members(); err != nil {
			return nil, 0, err
		}
		return g, i, nil
	}
	return nil, 0, ErrNoKeyPackage
}

// UnmarshalGroup reads a group's state that [Group.Marshal] made.
func UnmarshalGroup(state []byte) (*Group, error) {
	g, err := group.UnmarshalGroupState(state)
	if err != nil {
		return nil, fmt.Errorf("e2ee: reading the group's state: %w", err)
	}
	return &Group{g: g}, nil
}

// Marshal is the group's state, to keep (encrypted) between sessions. It
// holds the epoch's secrets.
func (g *Group) Marshal() ([]byte, error) {
	state, err := g.g.MarshalState()
	if err != nil {
		return nil, fmt.Errorf("e2ee: writing the group's state: %w", err)
	}
	return state, nil
}

// Chat is the group's chat: its id.
func (g *Group) Chat() uuid.UUID {
	id, _ := uuid.FromBytes(g.g.ID().AsSlice())
	return id
}

// Epoch is the group's epoch.
func (g *Group) Epoch() uint64 {
	return g.g.Epoch().AsUint64()
}

// ReadKey is the epoch's read key: the MLS exporter of the epoch, label
// [ReadKeyLabel], context the group id, [KeySize] bytes.
func (g *Group) ReadKey() ([]byte, error) {
	key, err := g.g.Export(ReadKeyLabel, g.g.ID().AsSlice(), KeySize)
	if err != nil {
		return nil, fmt.Errorf("e2ee: exporting the read key: %w", err)
	}
	return key, nil
}

// Members are the group's devices, in leaf order ([ErrForeignLeaf] when
// one is not a device).
func (g *Group) Members() ([]Member, error) {
	var out []Member
	for _, m := range g.g.GetMembers() {
		if m == nil || !m.Active {
			continue
		}
		user, key, err := deviceOfLeaf(m.Credential, g.g.MemberSigningKey(m.LeafIndex), ErrForeignLeaf)
		if err != nil {
			return nil, err
		}
		out = append(out, Member{Leaf: int(m.LeafIndex), User: user, DeviceKey: key})
	}
	slices.SortFunc(out, func(a, b Member) int { return a.Leaf - b.Leaf })
	return out, nil
}

// Commit removes the devices at the given leaves and adds the devices of
// the given key packages in one commit, made by the device, and moves the
// group to the next epoch. The welcome carries the ratchet tree, so added
// devices need nothing else. On error, the group is as it was.
func (g *Group) Commit(device Device, add [][]byte, remove []int) (Commit, error) {
	var out Commit
	err := g.transaction(func() error {
		for _, leaf := range remove {
			if _, err := g.g.RemoveMember(group.LeafNodeIndex(leaf)); err != nil {
				return fmt.Errorf("e2ee: removing leaf %d: %w", leaf, err)
			}
		}
		for _, encoded := range add {
			if err := g.addDevice(encoded); err != nil {
				return err
			}
		}
		var err error
		out, err = g.commit(device)
		return err
	})
	return out, err
}

// Apply applies a commit another device made (an MLS message, private or
// public), moving the group to the next epoch ([ErrNotMLS],
// [ErrForeignLeaf]). On error, the group is as it was.
func (g *Group) Apply(commit []byte) error {
	return g.transaction(func() error {
		msg, err := framing.UnmarshalMLSMessage(commit)
		if err != nil {
			return ErrNotMLS
		}
		epoch := g.Epoch()
		switch {
		case msg.PrivateMessage != nil:
			err = g.g.ProcessPrivateMessage(msg.PrivateMessage)
		case msg.PublicMessage != nil:
			err = g.g.ProcessPublicMessage(msg.PublicMessage)
		default:
			return ErrNotMLS
		}
		if err != nil {
			return fmt.Errorf("e2ee: applying the commit: %w", err)
		}
		if g.Epoch() != epoch+1 {
			return fmt.Errorf("%w: not a commit", ErrNotMLS)
		}
		_, err = g.Members()
		return err
	})
}

// joinWith joins from a welcome with one key package: false when the
// welcome was not made for it.
func joinWith(w *group.Welcome, kp KeyPackage) (*Group, bool) {
	decoded, err := decodeKeyPackage(kp.Encoded)
	if err != nil {
		return nil, false
	}
	priv, err := kp.Private.privateKeys()
	if err != nil {
		return nil, false
	}
	g, err := group.JoinFromWelcome(w, decoded, priv, nil)
	if err != nil {
		return nil, false
	}
	return &Group{g: g}, true
}

// addDevice proposes to add a device's key package.
func (g *Group) addDevice(encoded []byte) error {
	kp, err := decodeKeyPackage(encoded)
	if err != nil {
		return err
	}
	_, _, err = deviceOfLeaf(kp.LeafNode.Credential, kp.LeafNode.SignatureKeyBytes, ErrInvalidKeyPackage)
	if err != nil {
		return err
	}
	if _, err = g.g.AddMember(kp); err != nil {
		return fmt.Errorf("e2ee: adding a device: %w", err)
	}
	return nil
}

// commit commits the pending proposals: the commit as a public message,
// then the welcome for the devices added.
func (g *Group) commit(device Device) (Commit, error) {
	sig := ciphersuite.NewEd25519SignaturePrivateKey(device.Key)
	staged, err := g.g.Commit(sig, sig.PublicKey(), nil)
	if err != nil {
		return Commit{}, fmt.Errorf("e2ee: making the commit: %w", err)
	}
	joinerSecret := staged.JoinerSecret()
	if err = g.g.MergeCommit(staged); err != nil {
		return Commit{}, fmt.Errorf("e2ee: merging the commit: %w", err)
	}
	commitMsg := framing.NewMLSMessagePublic(&framing.PublicMessage{
		Content:       staged.AuthenticatedContent().Content,
		Auth:          staged.AuthenticatedContent().Auth,
		MembershipTag: staged.MembershipTag(),
	})
	out := Commit{Commit: commitMsg.Marshal()}
	var added []*keypackages.KeyPackage
	for _, p := range staged.Proposals() {
		if p.Type == group.ProposalTypeAdd && p.Add != nil {
			added = append(added, p.Add.KeyPackage)
		}
	}
	if len(added) == 0 {
		return out, nil
	}
	welcome, err := g.g.CreateWelcomeWithOpts(added, sig,
		group.WithJoinerSecret(joinerSecret),
		group.WithPSKIDs(staged.PskIDs()),
		group.WithPSKSecret(staged.RawPskSecret()),
		group.WithStagedCommit(staged),
		group.WithGroupInfoOptions(group.WithRatchetTree(true)),
	)
	if err != nil {
		return Commit{}, fmt.Errorf("e2ee: making the welcome: %w", err)
	}
	welcomeMsg := framing.MLSMessage{Welcome: welcome.Marshal()}
	out.Welcome = welcomeMsg.Marshal()
	return out, nil
}

// transaction runs fn, and puts the group back as it was when it fails.
func (g *Group) transaction(fn func() error) error {
	state, err := g.g.MarshalState()
	if err != nil {
		return fmt.Errorf("e2ee: writing the group's state: %w", err)
	}
	if err = fn(); err != nil {
		back, rerr := group.UnmarshalGroupState(state)
		if rerr != nil {
			return errors.Join(err, fmt.Errorf("e2ee: restoring the group: %w", rerr))
		}
		g.g = back
		return err
	}
	return nil
}
