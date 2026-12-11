package simplex

import (
	"codebase/src/message"
	"testing"
)

func TestSimplexMessageTypeName(t *testing.T) {
	tests := []struct {
		mtype message.SimplexMessageType
		want  string
	}{
		{message.SIMPLEXMessage_PROPOSAL, "proposal"},
		{message.SIMPLEXMessage_VOTE, "vote"},
		{message.SIMPLEXMessage_FINALIZE, "finalize"},
		{message.SIMPLEXMessage_VIEWCHANGE, "viewchange"},
		{message.SIMPLEXMessage_CLOCK, "clock"},
		{message.SimplexMessageType(0), "unknown"},
	}
	for _, test := range tests {
		if got := simplexMessageTypeName(test.mtype); got != test.want {
			t.Errorf("simplexMessageTypeName(%d) = %q, want %q", test.mtype, got, test.want)
		}
	}
}
