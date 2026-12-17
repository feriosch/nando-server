package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// MCPService serves every Tool at /mcp, to Connectors only. It is stateless, as Cloud Run may send each request
// to a different instance.
type MCPService struct {
	connectors          model.ConnectorsRepository
	tools               []model.Tool
	toolsDescriptions   []string     // in the order the providers were added
	handler             http.Handler // the MCP Go SDK's Streamable HTTP transport
	resourceMetadataURL string       // where a Connector learns how to get a token
	now                 func() time.Time
}

// NewMCP takes the API's own URL, https://api.<domain>.
func NewMCP(connectors model.ConnectorsRepository, apiURL string, now func() time.Time) *MCPService {
	s := &MCPService{
		connectors:          connectors,
		resourceMetadataURL: apiURL + "/.well-known/oauth-protected-resource",
		now:                 now,
	}
	s.handler = mcp.NewStreamableHTTPHandler(s.server, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return s
}

// AddToolProvider panics, at startup, if p doesn't describe its Tools, or if one of them can't be served or has
// another Tool's name. Then it adds nothing of p.
func (s *MCPService) AddToolProvider(p model.ToolProvider) {
	tools := p.Tools()
	if len(tools) == 0 {
		return
	}
	description := strings.TrimSpace(p.ToolsDescription())
	if description == "" {
		panic(errors.New("AddToolProvider: Tools without a description of what they let a Connector do"))
	}
	names := map[string]bool{}
	for _, t := range s.tools {
		names[t.Name] = true
	}
	for _, t := range tools {
		if err := checkTool(t); err != nil {
			panic(fmt.Errorf("AddToolProvider: %w", err))
		}
		if names[t.Name] {
			panic(fmt.Errorf("AddToolProvider: two Tools are named %q", t.Name))
		}
		names[t.Name] = true
	}
	s.tools = append(s.tools, tools...)
	s.toolsDescriptions = append(s.toolsDescriptions, description)
}

func (s *MCPService) ToolsDescriptions() []string {
	return append([]string{}, s.toolsDescriptions...)
}

func checkTool(t model.Tool) error {
	var schema struct {
		Type string `json:"type"`
	}
	switch {
	case t.Name == "":
		return errors.New("a Tool has no name")
	case t.Handle == nil:
		return fmt.Errorf("tool %q has no handler", t.Name)
	case json.Unmarshal(t.InputSchema, &schema) != nil || schema.Type != "object":
		return fmt.Errorf(`tool %q's input schema must be a JSON Schema of type "object"`, t.Name)
	}
	return nil
}

func (s *MCPService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/mcp", s.serveMCP)
}

// serveMCP answers a Connector with an unexpired access token. Anyone else is told where to get one.
func (s *MCPService) serveMCP(w http.ResponseWriter, r *http.Request) {
	// The scheme is case-insensitive (RFC 7235 section 2.1).
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		s.unauthorized(w)
		return
	}
	now := s.now()
	connector := s.connectors.FindByAccessToken(r.Context(), utils.Sha256Of(token), now)
	if connector.IsError() {
		if errors.Is(connector.Error(), utils.ErrNotFound) {
			s.unauthorized(w)
			return
		}
		utils.ServerError(w, connector.Error())
		return
	}
	// Failing to record this doesn't refuse the Connector.
	usedMarking := s.connectors.MarkUsed(r.Context(), connector.MustGet().ID, now)
	if usedMarking.IsError() {
		log.Printf("record Connector %s as used: %v", connector.MustGet().ID, usedMarking.Error())
	}
	s.handler.ServeHTTP(w, r)
}

// unauthorized says where to start OAuth (RFC 9728 section 5.1).
func (s *MCPService) unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", fmt.Sprintf("Bearer resource_metadata=%q", s.resourceMetadataURL))
	http.Error(w, "a Connector access token is required", http.StatusUnauthorized)
}

func (s *MCPService) server(*http.Request) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "nando", Version: "1.0"}, nil)
	for _, tool := range s.tools {
		destructive := tool.Destructive
		server.AddTool(&mcp.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: tool.ReadOnly, DestructiveHint: &destructive},
		}, handleTool(tool))
	}
	return server
}

// handleTool answers with JSON, also as structured content if it is an object, or with images, or both. An error
// is the Tool's failure, for the Connector's model to read.
func handleTool(tool model.Tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		arguments := req.Params.Arguments
		if len(arguments) == 0 {
			arguments = json.RawMessage(`{}`)
		}
		result, err := tool.Handle(ctx, arguments)
		if err != nil {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil
		}
		if image, ok := result.(model.Image); ok {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{MIMEType: image.MIMEType, Data: image.Data}}}, nil
		}
		var images []model.Image
		if with, ok := result.(model.WithImages); ok {
			result, images = with.Result, with.Images
		}
		var text bytes.Buffer
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(result); err != nil {
			return nil, fmt.Errorf("tool %s: %w", tool.Name, err)
		}
		encoded := bytes.TrimSpace(text.Bytes())
		answer := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(encoded)}}}
		if bytes.HasPrefix(encoded, []byte("{")) {
			answer.StructuredContent = json.RawMessage(encoded)
		}
		for _, image := range images {
			answer.Content = append(answer.Content, &mcp.ImageContent{MIMEType: image.MIMEType, Data: image.Data})
		}
		return answer, nil
	}
}
