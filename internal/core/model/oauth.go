package model

// ProtectedResourceMetadataJSON describes /mcp (RFC 9728).
type ProtectedResourceMetadataJSON struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
}

// AuthorizationServerMetadataJSON is RFC 8414.
type AuthorizationServerMetadataJSON struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
}

// OAuthErrorJSON is RFC 6749 section 5.2 and RFC 7591 section 3.2.2.
type OAuthErrorJSON struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}
