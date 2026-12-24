package chat

import (
	"fmt"
	"regexp"
	"strings"
)

const MaxMessage = 64 * 1024

var validID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._@-]{0,63}$`)

func ValidID(id string) bool { return validID.MatchString(id) }
func ParseMessage(line string) (string, string, error) {
	if len(line) > MaxMessage || !strings.HasPrefix(line, "To:") {
		return "", "", fmt.Errorf("use To:user1, message")
	}
	to, body, ok := strings.Cut(strings.TrimPrefix(line, "To:"), ",")
	to, body = strings.TrimSpace(to), strings.TrimSpace(body)
	if !ok || !ValidID(to) || body == "" {
		return "", "", fmt.Errorf("use To:user1, message (valid ID and nonempty message required)")
	}
	return to, body, nil
}
