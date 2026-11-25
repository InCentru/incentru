package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// chatBlob seals plain exactly as runSealedChat seals a chat's blob of that kind.
func chatBlob(t *testing.T, k *rundata.Key, kind, chat, user, plain string) *agentv2.SealedData {
	t.Helper()
	d, err := rundata.SealAs(k, chatContext(kind, k.ID(), chatOrg, chat, user), []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestViewShowsAChatToItsOwner(t *testing.T) {
	v := loadViewVectors(t)
	c := v.Valid[0] // A approves member C (user "3")
	a := viewNode(t, c, true, Config{})
	k := a.runDataKey()
	device, priv := v.holder(t, "C")
	plain := map[string]string{"m1": `"hello Ada Example"`, "t1": `{"sent":[],"answer":{"content":"hi Ada Example"}}`}

	a.onAssign(viewTask("t_chat", &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(),
		Sealed: map[string]*agentv2.SealedData{
			"m1": chatBlob(t, k, chatMessage, "c_1", "3", plain["m1"]),
			"t1": chatBlob(t, k, chatTurn, "c_1", "3", plain["t1"]),
		},
		Chat: &agentv2.ViewChat{ChatId: "c_1", Kinds: map[string]string{"m1": chatMessage, "t1": chatTurn}}}))
	got := viewOutput(t, a, "t_chat")
	for id, want := range plain {
		s, err := secrets.Unseal(priv, got[id], secrets.ViewInfo(device, id))
		if err != nil || s != want {
			t.Fatalf("%s: %q, %v", id, s, err)
		}
	}
}

func TestViewChatRefusals(t *testing.T) {
	v := loadViewVectors(t)
	c := v.Valid[0]
	device, _ := v.holder(t, "C")
	other, err := rundata.NewKey("another-org-key-material")
	if err != nil {
		t.Fatal(err)
	}
	const msg = `"hello Ada Example"`
	permanent := agentv2.ErrorCode_ERROR_CODE_PERMANENT
	invalidCode := agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT
	// one builds a chat View of one blob b0 sealed as sealKind for chat/user, named as viewKind.
	one := func(k *rundata.Key, sealKind, chat, user, viewKind string) *agentv2.View {
		return &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(),
			Sealed: map[string]*agentv2.SealedData{"b0": chatBlob(t, k, sealKind, chat, user, msg)},
			Chat:   &agentv2.ViewChat{ChatId: "c_1", Kinds: map[string]string{"b0": viewKind}}}
	}
	cases := []struct {
		name    string
		view    func(k *rundata.Key) *agentv2.View
		code    agentv2.ErrorCode
		release bool
		unenrol bool
	}{
		{"another user's chat", func(k *rundata.Key) *agentv2.View { return one(k, chatMessage, "c_1", "1", chatMessage) }, permanent, false, false},
		{"another chat", func(k *rundata.Key) *agentv2.View { return one(k, chatMessage, "c_2", "3", chatMessage) }, permanent, false, false},
		{"a state blob named as a message", func(k *rundata.Key) *agentv2.View { return one(k, "state", "c_1", "3", chatMessage) }, permanent, false, false},
		{"a message named as a turn", func(k *rundata.Key) *agentv2.View { return one(k, chatMessage, "c_1", "3", chatTurn) }, permanent, false, false},
		{"state named in kinds", func(k *rundata.Key) *agentv2.View { return one(k, "state", "c_1", "3", "state") }, invalidCode, false, false},
		{"a blob with no kind", func(k *rundata.Key) *agentv2.View {
			x := one(k, chatMessage, "c_1", "3", chatMessage)
			x.Chat.Kinds = map[string]string{"b1": chatMessage}
			return x
		}, invalidCode, false, false},
		{"a kind with no blob", func(k *rundata.Key) *agentv2.View {
			x := one(k, chatMessage, "c_1", "3", chatMessage)
			x.Chat.Kinds["b1"] = chatTurn
			return x
		}, invalidCode, false, false},
		{"a bad chat id", func(k *rundata.Key) *agentv2.View {
			x := one(k, chatMessage, "c_1", "3", chatMessage)
			x.Chat.ChatId = "a b"
			return x
		}, invalidCode, false, false},
		{"chat with query", func(k *rundata.Key) *agentv2.View {
			x := one(k, chatMessage, "c_1", "3", chatMessage)
			x.Query = &agentv2.ViewQuery{}
			return x
		}, invalidCode, false, false},
		{"not enrolled", func(k *rundata.Key) *agentv2.View { return one(k, chatMessage, "c_1", "3", chatMessage) }, permanent, false, true},
		{"blob under another key", func(*rundata.Key) *agentv2.View { return one(other, chatMessage, "c_1", "3", chatMessage) }, 0, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := viewNode(t, c, true, Config{})
			if tc.unenrol {
				a.state.OrgID = ""
			}
			a.onAssign(viewTask("t", tc.view(a.runDataKey())))
			r := result(t, a, "t")
			if tc.release {
				if got := r.GetReleased().GetReason(); got != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
					t.Fatalf("got %v, want released ORG_KEY_UNAVAILABLE", r)
				}
				return
			}
			f := r.GetFailed()
			if f.GetError().GetCode() != tc.code || !f.GetNoSideEffects() || strings.Contains(f.GetError().GetMessage(), "Ada") {
				t.Fatalf("got %v, want %v", r, tc.code)
			}
		})
	}
}

func TestHelloDeclaresViewChat(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	if !slices.Contains(a.hello().GetCapabilities(), "view-chat") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
	n, _ := newAgent(t, "agt_2", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if slices.Contains(n.hello().GetCapabilities(), "view-chat") {
		t.Fatalf("org_key never declares view-chat: %v", n.hello().GetCapabilities())
	}
}
