package runner

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	bulkyMessageBytes   = 1500
	messagePreviewBytes = 300
	spilledMessagesDir  = "spilled-messages"
)

func injectedMessageBody(dbPath string, msg Message) (string, error) {
	if len(msg.Body) <= bulkyMessageBytes {
		return msg.Body, nil
	}
	path, err := filepath.Abs(filepath.Join(filepath.Dir(dbPath), spilledMessagesDir, msg.ID+".txt"))
	if err != nil {
		return "", fmt.Errorf("spill message %s: %w", msg.ID, err)
	}
	if err := writeFileAtomically(path, []byte(msg.Body)); err != nil {
		return "", fmt.Errorf("spill message %s: %w", msg.ID, err)
	}
	preview := strings.ToValidUTF8(msg.Body[:messagePreviewBytes], "")
	return fmt.Sprintf("%s… [preview of %d bytes; read the whole message in %s ]", preview, len(msg.Body), path), nil
}
