// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// An MCP client with an in-process browser for the authorization redirect.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const redirect = "http://127.0.0.1:9881/callback"

func browser(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
	hc := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(args.URL)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	match := regexp.MustCompile(`name="request" value="([^"]+)"`).FindSubmatch(b)
	if match == nil {
		return nil, fmt.Errorf("sign-in page: %d", res.StatusCode)
	}
	u := res.Request.URL
	origin := u.Scheme + "://" + u.Host
	form := url.Values{"request": {string(match[1])}, "code": {os.Getenv("APP_CODE")}}
	req, _ := http.NewRequestWithContext(ctx, "POST", origin+"/authorize", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	req.AddCookie(res.Cookies()[0])
	confirm, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer confirm.Body.Close()
	dest, err := confirm.Location()
	if err != nil {
		return nil, fmt.Errorf("sign-in confirmation (%d): %w", confirm.StatusCode, err)
	}
	q := dest.Query()
	return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	config := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL: redirect, AuthorizationCodeFetcher: browser,
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Example Go", TokenEndpointAuthMethod: "none", RedirectURIs: []string{redirect}, GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
		}},
	}
	if doc := os.Getenv("MCP_CLIENT_DOCUMENT"); doc != "" {
		config.DynamicClientRegistrationConfig = nil
		config.ClientIDMetadataDocumentConfig = &auth.ClientIDMetadataDocumentConfig{URL: doc}
	}
	h, err := auth.NewAuthorizationCodeHandler(config)
	if err != nil {
		log.Fatal(err)
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "example-go", Version: "1.0"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: os.Getenv("MCP_URL"), OAuthHandler: h}, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	l, err := s.ListTools(ctx, nil)
	if err != nil || len(l.Tools) == 0 {
		log.Fatal("list tools: ", err)
	}
	r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "connections", Arguments: map[string]any{}})
	if err != nil || r.IsError || len(r.Content) == 0 {
		log.Fatal("call connections: ", err)
	}
}
