package model

import (
	"context"
	"encoding/json"
)

// Tool is an action Connectors can use over MCP.
type Tool struct {
	Name        string          // unique, such as japanese_search
	Description string          // for the Connector's model
	InputSchema json.RawMessage // of type object
	ReadOnly    bool
	Destructive bool // deletes, merges or moves data
	// Handle returns the result, sent as JSON, or an Image or WithImages.
	Handle func(ctx context.Context, arguments json.RawMessage) (any, error)
}

type ToolProvider interface {
	Tools() []Tool
	// ToolsDescription follows "It will be able to" on the consent page.
	ToolsDescription() string
}

// Image is a Tool's result sent as an image.
type Image struct {
	MIMEType string // such as image/jpeg
	Data     []byte
}

// WithImages is a Tool's JSON result followed by images.
type WithImages struct {
	Result any
	Images []Image
}
