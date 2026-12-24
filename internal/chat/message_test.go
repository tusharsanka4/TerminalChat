package chat

import "testing"

func TestParseMessage(t *testing.T) {
	for _, line := range []string{"hello", "To:, hi", "To:user 1, hi", "To:user1,  ", "to:user1, hi"} {
		if _, _, err := ParseMessage(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	to, body, err := ParseMessage("To:user1, hello, world")
	if err != nil || to != "user1" || body != "hello, world" {
		t.Fatalf("%q %q %v", to, body, err)
	}
}
