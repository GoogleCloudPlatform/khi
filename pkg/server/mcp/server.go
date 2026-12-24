// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package mcp

import (
	"context"
	"net/http"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/constants"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
)

// serverInstructions is the guidance that the initialize response gives to agents.
// It stays within 500 characters because some clients truncate longer instructions, and detailed usage belongs to skills.
const serverInstructions = "KHI builds K8s timelines from logs. " +
	"Read khi://inspections, khi://inspection-types, khi://remote-storage. " +
	"Run create_inspection, update_inspection_features, dry_run_inspection (Errors: 0), approve_confirmation, run_inspection, wait_inspection. " +
	"Use search_timelines, search_logs, render_timelines, get_timeline_logs, get_log, get_resource_revisions/manifest/diff; request_report_upload/validate_report/render_report; export_inspection, remote storage. " +
	"Use Filter vocabulary CEL; show Applied filter."

// DomainHandler registers tools, resources, and resource templates to an MCP server.
type DomainHandler interface {
	// Register registers the domain's MCP tools, resources, and resource templates on srv.
	Register(srv *mcpsdk.Server)
}

// Server wraps an MCP server with Streamable HTTP and SSE handlers.
type Server struct {
	mcpServer         *mcpsdk.Server
	streamableHandler *mcpsdk.StreamableHTTPHandler
	sseHandler        *mcpsdk.SSEHandler
}

// NewServer creates a new Server instance and registers the provided domain handlers.
func NewServer(handlers ...DomainHandler) *Server {
	impl := &mcpsdk.Implementation{
		Name:    "khi",
		Version: constants.VERSION,
	}
	mcpServer := mcpsdk.NewServer(impl, &mcpsdk.ServerOptions{Instructions: serverInstructions})
	mcpServer.AddReceivingMiddleware(nonInteractiveMiddleware())
	// DisableLocalhostProtection delegates Host validation to KHI's global
	// HostValidationMiddleware so --allowed-hosts works behind loopback proxies
	// and rejected requests return KHI's static 403 body without reflecting Host.
	s := &Server{
		mcpServer: mcpServer,
		streamableHandler: mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server {
			return mcpServer
		}, &mcpsdk.StreamableHTTPOptions{
			DisableLocalhostProtection: true,
		}),
		sseHandler: mcpsdk.NewSSEHandler(func(*http.Request) *mcpsdk.Server {
			return mcpServer
		}, &mcpsdk.SSEOptions{
			DisableLocalhostProtection: true,
		}),
	}
	for _, h := range handlers {
		s.RegisterHandler(h)
	}
	return s
}

// RegisterHandler registers a domain handler to the underlying MCP server.
func (s *Server) RegisterHandler(handler DomainHandler) {
	handler.Register(s.mcpServer)
}

// HTTPHandler returns the http.Handler for the Streamable HTTP transport (/mcp).
func (s *Server) HTTPHandler() http.Handler {
	return s.streamableHandler
}

// SSEHandler returns the http.Handler for the SSE transport (/mcp/sse).
func (s *Server) SSEHandler() http.Handler {
	return s.sseHandler
}

// AddResource registers resource on srv and records resource.URI in request metadata before invoking handler.
func AddResource(srv *mcpsdk.Server, resource *mcpsdk.Resource, handler mcpsdk.ResourceHandler) {
	uri := resource.URI
	srv.AddResource(resource, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		metadata.SetResourceTemplate(ctx, uri)
		return handler(ctx, req)
	})
}

// AddResourceTemplate registers tmpl on srv and records tmpl.URITemplate in request metadata before invoking handler.
func AddResourceTemplate(srv *mcpsdk.Server, tmpl *mcpsdk.ResourceTemplate, handler mcpsdk.ResourceHandler) {
	uriTemplate := tmpl.URITemplate
	srv.AddResourceTemplate(tmpl, func(ctx context.Context, req *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		metadata.SetResourceTemplate(ctx, uriTemplate)
		return handler(ctx, req)
	})
}

func nonInteractiveMiddleware() mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			return next(popup.WithNonInteractive(ctx), method, req)
		}
	}
}
