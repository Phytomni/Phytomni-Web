package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client is a thin HTTP wrapper around the Bot phytomni-api surface. Legacy
// user-principal calls present the ptm_<web> key; canonical V2 execution calls
// present the environment-only Web service identity and explicit owner.
type Client struct {
	http                *http.Client
	baseURL             string
	userKey             string
	deliveryNegotiation *DeliveryContractNegotiation
}

// NewClient builds a Client using the global fallback timeout.
func NewClient() *Client {
	return NewClientWithTimeout(
		time.Duration(BotConfig.TimeoutSeconds) * time.Second,
	)
}

// NewClientWithTimeout builds a Client for one explicitly bounded request
// class without mutating the process-wide BotConfig.
func NewClientWithTimeout(timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = time.Duration(BotConfig.TimeoutSeconds) * time.Second
	}
	return &Client{
		http:    &http.Client{Timeout: timeout},
		baseURL: BotConfig.BaseURL,
		userKey: BotConfig.UserAPIKey,
	}
}

// NewStreamingClient builds a Client for long-lived SSE responses. The request
// context still cancels the call; the http.Client has no whole-body deadline.
func NewStreamingClient() *Client {
	return &Client{
		http:    &http.Client{},
		baseURL: BotConfig.BaseURL,
		userKey: BotConfig.UserAPIKey,
	}
}

// ErrBotTimeout marks a Web→Bot relay call that exceeded the HTTP client
// timeout (or had its context deadline expire) before the Bot replied. It is a
// wrapped sentinel so queryErrorStatus can map it to 504 instead of a generic
// 500. Distinct from APIError, which is a decoded non-2xx Bot *response*.
var ErrBotTimeout = errors.New("bot relay timed out")

// ResponseMeta carries correlation and status metadata from a completed Bot
// response. BotRequestID is intentionally separate from Web's request id;
// callers must continue to use the Web context id for client-facing errors.
type ResponseMeta struct {
	StatusCode   int
	BotRequestID string
}

// isTimeoutErr reports whether err is a transport/deadline timeout (client
// Timeout trip, context deadline, or a net.Error with Timeout()).
func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func wrapTransportError(err error) error {
	if isTimeoutErr(err) {
		return fmt.Errorf("%w: %v", ErrBotTimeout, err)
	}
	return err
}

func responseMeta(resp *http.Response) ResponseMeta {
	if resp == nil {
		return ResponseMeta{}
	}
	return ResponseMeta{
		StatusCode:   resp.StatusCode,
		BotRequestID: resp.Header.Get("X-Request-Id"),
	}
}

func preferBotRequestID(err error, requestID string) error {
	if requestID == "" {
		return err
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		apiErr.RequestID = requestID
	}
	return err
}

// APIError is a non-2xx Bot response decoded into a typed error so callers can
// distinguish a client-correctable status (surfaced to the Web app) from a 5xx
// or transport failure (kept generic). Message stays out of Error() because it
// can contain user input; SurfaceableMessage is the only user-facing accessor.
type APIError struct {
	Method    string
	Path      string
	Status    int
	Code      string
	Message   string
	Stage     string
	Retryable bool
	RequestID string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("bot request failed: status %d", e.Status)
}

// botError turns a non-2xx response into a typed *APIError, preferring the
// uniform Bot error envelope and otherwise retaining status metadata only.
func botError(method, path string, status int, raw []byte) error {
	e := &APIError{Method: method, Path: path, Status: status}
	var safe struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
			Stage     string `json:"stage"`
			Retryable bool   `json:"retryable"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &safe) == nil && safe.Error.Code != "" {
		e.Code = safe.Error.Code
		e.Message = safe.Error.Message
		e.RequestID = safe.Error.RequestID
		e.Stage = safe.Error.Stage
		e.Retryable = safe.Error.Retryable
		return e
	}
	var be BotError
	if json.Unmarshal(raw, &be) == nil && be.Error.Message != "" {
		e.Message = be.Error.Message
		e.RequestID = be.Error.RequestID
	}
	return e
}

// SurfaceableMessage reports whether err is a client-correctable Bot error
// whose message is safe to show the end user. It surfaces 4xx (e.g. a
// resolve/validation failure) but deliberately not 401/403 (a Web↔Bot auth
// misconfig must not bounce the user to /login) nor 5xx/transport errors
// (which may leak internals).
func SurfaceableMessage(err error) (string, bool) {
	var ae *APIError
	if errors.As(err, &ae) && ae.Message != "" &&
		ae.Status >= 400 && ae.Status < 500 && ae.Status != 401 && ae.Status != 403 {
		return ae.Message, true
	}
	return "", false
}

// doJSONWithMeta sends an optional JSON body, captures response metadata, and
// decodes a JSON response into out.
func (c *Client) doJSONWithMeta(ctx context.Context, method, path string, body, out interface{}) (ResponseMeta, error) {
	return c.doJSONWithMetaOptions(ctx, method, path, body, out, false)
}

// doJSONWithMetaOptions is the shared JSON transport with an opt-in strict
// decoder for response envelopes whose identity controls a cross-service
// write. Ordinary Bot responses keep encoding/json's existing behavior; the
// Agent-run responses opt in so duplicate object keys cannot become a
// last-value-wins agent/run identity.
func (c *Client) doJSONWithMetaOptions(ctx context.Context, method, path string, body, out interface{}, rejectDuplicateKeys bool) (ResponseMeta, error) {
	return c.doJSONWithMetaOptionsAndIdempotency(ctx, method, path, body, out, rejectDuplicateKeys, "")
}

func (c *Client) doJSONWithMetaOptionsAndIdempotency(ctx context.Context, method, path string, body, out interface{}, rejectDuplicateKeys bool, idempotencyKey string) (ResponseMeta, error) {
	return c.doJSONWithMetaOptionsAndTransport(ctx, method, path, body, out, rejectDuplicateKeys, idempotencyKey, "")
}

func (c *Client) doJSONWithMetaOptionsAndTransport(ctx context.Context, method, path string, body, out interface{}, rejectDuplicateKeys bool, idempotencyKey, executionID string) (ResponseMeta, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return ResponseMeta{}, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return ResponseMeta{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.userKey)
	c.applyDeliveryHeaders(req)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	if executionID != "" {
		req.Header.Set("X-Phyto-Execution-Id", executionID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return ResponseMeta{}, wrapTransportError(err)
	}
	defer resp.Body.Close()
	meta := responseMeta(resp)
	raw, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return meta, wrapTransportError(readErr)
	}
	if rejectDuplicateKeys && (resp.StatusCode >= 200 && resp.StatusCode < 300 || strictUploadControlErrorPath(method, path)) {
		if err := rejectDuplicateJSONKeys(raw); err != nil {
			return meta, err
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return meta, preferBotRequestID(botError(method, path, resp.StatusCode, raw), meta.BotRequestID)
	}
	if out != nil {
		return meta, json.Unmarshal(raw, out)
	}
	return meta, nil
}

func strictUploadControlErrorPath(method, path string) bool {
	return method == http.MethodPost && (path == "/v1/files" ||
		strings.HasPrefix(path, "/v1/files/") && strings.HasSuffix(path, "/capability"))
}

var errDuplicateJSONKey = errors.New("duplicate JSON object key")

// rejectDuplicateJSONKeys walks one complete JSON value and rejects duplicate
// keys at every object depth. encoding/json intentionally keeps the last value
// for duplicate keys; that is unsafe for the Expert envelope because a
// duplicate agent/run_id could change the identity after validation.
func rejectDuplicateJSONKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := walkJSONValue(decoder); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func walkJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}

	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("JSON object key is not a string")
			}
			if _, duplicate := seen[key]; duplicate {
				return fmt.Errorf("%w: %q", errDuplicateJSONKey, key)
			}
			seen[key] = struct{}{}
			if err := walkJSONValue(decoder); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim('}') {
			return errors.New("JSON object did not close")
		}
	case '[':
		for decoder.More() {
			if err := walkJSONValue(decoder); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim(']') {
			return errors.New("JSON array did not close")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

// doJSON sends an optional JSON body and decodes a JSON response into out.
func (c *Client) doJSON(ctx context.Context, method, path string, body, out interface{}) error {
	_, err := c.doJSONWithMeta(ctx, method, path, body, out)
	return err
}

// ChatCompletion runs a sync chat model (stream=false) and returns the
// formatted answer envelope.
func (c *Client) ChatCompletion(ctx context.Context, req ChatCompletionRequest) (*ChatCompletionResponse, error) {
	response, _, err := c.ChatCompletionWithMeta(ctx, req)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// ChatCompletionWithMeta runs a sync chat model (stream=false) and returns
// the formatted answer envelope plus Bot response metadata.
func (c *Client) ChatCompletionWithMeta(ctx context.Context, req ChatCompletionRequest) (*ChatCompletionResponse, ResponseMeta, error) {
	req.Stream = false
	var out ChatCompletionResponse
	meta, err := c.doJSONWithMetaOptionsAndTransport(ctx, http.MethodPost, "/v1/chat/completions", req, &out, false, "", req.ExecutionID)
	if err == nil && req.Conversation != nil {
		err = validateResponseContext(out.ConversationContext, req.Conversation.TurnID)
	}
	return &out, meta, err
}

// ChatCompletionStreamWithMeta opens a streaming chat completion and returns
// the raw SSE body together with metadata from the stream setup response.
func (c *Client) ChatCompletionStreamWithMeta(ctx context.Context, req ChatCompletionRequest) (io.ReadCloser, ResponseMeta, error) {
	req.Stream = true
	b, err := json.Marshal(req)
	if err != nil {
		return nil, ResponseMeta{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/chat/completions", bytes.NewReader(b))
	if err != nil {
		return nil, ResponseMeta{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.userKey)
	c.applyDeliveryHeaders(httpReq)
	if req.ExecutionID != "" {
		httpReq.Header.Set("X-Phyto-Execution-Id", req.ExecutionID)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, ResponseMeta{}, wrapTransportError(err)
	}
	meta := responseMeta(resp)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, meta, wrapTransportError(readErr)
		}
		return nil, meta, preferBotRequestID(botError(http.MethodPost, "/v1/chat/completions", resp.StatusCode, raw), meta.BotRequestID)
	}
	return resp.Body, meta, nil
}

// RunStreamWithMeta opens the owner-scoped AG-UI resume stream for one Bot run.
func (c *Client) RunStreamWithMeta(ctx context.Context, runID string, after int64) (io.ReadCloser, ResponseMeta, error) {
	path := "/v1/runs/" + url.PathEscape(runID) + "/stream"
	if after > 0 {
		path += "?after=" + strconv.FormatInt(after, 10)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, ResponseMeta{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.userKey)
	c.applyDeliveryHeaders(httpReq)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, ResponseMeta{}, wrapTransportError(err)
	}
	meta := responseMeta(resp)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, meta, wrapTransportError(readErr)
		}
		return nil, meta, preferBotRequestID(botError(http.MethodGet, path, resp.StatusCode, raw), meta.BotRequestID)
	}
	return resp.Body, meta, nil
}

// InvokeAgent submits a run to a remote/long-running agent by slug.
func (c *Client) InvokeAgent(ctx context.Context, slug string, req AgentRunRequest) (*AgentRunResponse, error) {
	response, _, err := c.InvokeAgentWithMeta(ctx, slug, req)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// InvokeAgentWithMeta submits a run and returns Bot response metadata.
func (c *Client) InvokeAgentWithMeta(ctx context.Context, slug string, req AgentRunRequest) (*AgentRunResponse, ResponseMeta, error) {
	var out AgentRunResponse
	meta, err := c.doJSONWithMetaOptionsAndTransport(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(slug)+"/runs", req, &out, true, req.IdempotencyKey, req.ExecutionID)
	if err == nil && req.Conversation != nil {
		err = validateResponseContext(out.ConversationContext, req.Conversation.TurnID)
	}
	return &out, meta, err
}

// RouteQuery dispatches an Expert-mode query to Bot's MCP semantic router,
// which selects and runs the appropriate agent and returns the agent.run shape.
func (c *Client) RouteQuery(ctx context.Context, req RouteQueryRequest) (*RouteQueryResponse, error) {
	response, _, err := c.RouteQueryWithMeta(ctx, req)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// RouteQueryWithMeta dispatches an Expert-mode query and returns Bot response
// metadata alongside the agent.run-shaped response.
func (c *Client) RouteQueryWithMeta(ctx context.Context, req RouteQueryRequest) (*RouteQueryResponse, ResponseMeta, error) {
	var out RouteQueryResponse
	meta, err := c.doJSONWithMetaOptionsAndTransport(ctx, http.MethodPost, "/v1/query/route", req, &out, true, "", req.ExecutionID)
	if err == nil && req.Conversation != nil {
		err = validateResponseContext(out.ConversationContext, req.Conversation.TurnID)
	}
	return &out, meta, err
}

// ListRuns fetches every run for a dialogue in one call (server-side filter).
func (c *Client) ListRuns(ctx context.Context, dialogueID string) (*RunsListResponse, error) {
	q := url.Values{}
	q.Set("dialogue_id", dialogueID)
	var out RunsListResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/runs?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetRun fetches a single run by id.
func (c *Client) GetRun(ctx context.Context, runID string) (*RunRecord, error) {
	response, _, err := c.GetRunWithMeta(ctx, runID)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// GetRunWithMeta fetches a single run by id and returns Bot response metadata.
func (c *Client) GetRunWithMeta(ctx context.Context, runID string) (*RunRecord, ResponseMeta, error) {
	var out RunRecord
	meta, err := c.doJSONWithMeta(ctx, http.MethodGet, "/v1/runs/"+url.PathEscape(runID), nil, &out)
	return &out, meta, err
}

// CancelRun asks Bot to cancel one owner-scoped run and last-claim jobs.
func (c *Client) CancelRun(ctx context.Context, runID string) (*RunRecord, error) {
	response, _, err := c.CancelRunWithMeta(ctx, runID)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// CancelRunWithMeta cancels one owner-scoped run and returns Bot metadata.
// The response identity is persisted, so the decoder rejects duplicate keys.
func (c *Client) CancelRunWithMeta(ctx context.Context, runID string) (*RunRecord, ResponseMeta, error) {
	var out RunRecord
	meta, err := c.doJSONWithMetaOptions(
		ctx,
		http.MethodPost,
		"/v1/runs/"+url.PathEscape(runID)+"/cancel",
		nil,
		&out,
		true,
	)
	return &out, meta, err
}

// RetryRunDelivery starts or observes one idempotent archive-delivery retry.
// Bot returns only the new pending delivery revision; scientific work is not
// resubmitted by this command.
func (c *Client) RetryRunDelivery(ctx context.Context, runID string) (*RunDelivery, error) {
	var raw json.RawMessage
	_, err := c.doJSONWithMetaOptions(
		ctx,
		http.MethodPost,
		"/v1/runs/"+url.PathEscape(runID)+"/delivery/retry",
		nil,
		&raw,
		true,
	)
	if err != nil {
		return nil, err
	}
	delivery, err := DecodeRunDelivery(raw, "", nil)
	if err != nil {
		return nil, err
	}
	if delivery.Status != "pending" {
		return nil, fmt.Errorf("delivery retry returned non-pending state")
	}
	return &delivery, nil
}

// GetRunLogs fetches the task logs for a run (used by the update-log path).
func (c *Client) GetRunLogs(ctx context.Context, runID string) (*RunLogsResponse, error) {
	var out RunLogsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/runs/"+url.PathEscape(runID)+"/logs", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetAgents lists the agents Bot exposes (used for startup slug validation).
func (c *Client) GetAgents(ctx context.Context) (*AgentsListResponse, error) {
	response, _, err := c.GetAgentsWithMeta(ctx)
	if err != nil {
		return nil, err
	}
	return response, nil
}

// GetAgentsWithMeta lists the agents Bot exposes and returns response
// metadata for startup diagnostics.
func (c *Client) GetAgentsWithMeta(ctx context.Context) (*AgentsListResponse, ResponseMeta, error) {
	var out AgentsListResponse
	meta, err := c.doJSONWithMeta(ctx, http.MethodGet, "/v1/agents", nil, &out)
	return &out, meta, err
}
