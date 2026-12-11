package humbird

import (
	"codebase/src/message"
	"testing"
)

func TestHumbird2MessageTypeName(t *testing.T) {
	tests := []struct {
		mtype message.HBMessageType
		want  string
	}{
		{message.HBMessage_PROPOSAL, "proposal"},
		{message.HBMessage_VOTE, "vote"},
		{message.HBMessage_CERC, "cerc"},
		{message.HBMessage_COMMIT, "commit"},
		{message.HBMessageType(0), "unknown"},
	}
	for _, test := range tests {
		if got := humbird2MessageTypeName(test.mtype); got != test.want {
			t.Errorf("humbird2MessageTypeName(%d) = %q, want %q", test.mtype, got, test.want)
		}
	}
}
