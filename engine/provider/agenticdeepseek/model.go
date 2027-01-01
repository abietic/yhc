package agenticdeepseek

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"path"
	"strings"
	"sync/atomic"

	"github.com/abietic/yhc/engine/internal/providerdiag"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const modelType = "AgenticDeepSeek"

var _ model.AgenticModel = (*Model)(nil)

// Model is an immutable Eino AgenticModel backed by DeepSeek's Responses API.
// Per-call tools and overrides are carried by model.Option, so one instance is
// safe to share across concurrent requests.
type Model struct {
	httpClient *http.Client
	endpoint   string
	apiKey     string

	model                  string
	maxOutputTokens        *int
	temperature            *float32
	topP                   *float32
	topLogProbs            *int
	reasoningEffort        ReasoningEffort
	textFormat             *TextFormat
	userID                 string
	maxSSEEventBytes       int
	optimizeImageTransport bool
	application            *ApplicationConfig
}

// New creates a dedicated DeepSeek Responses AgenticModel. It performs only
// local validation and never contacts the provider.
func New(_ context.Context, config *Config) (*Model, error) {
	if config == nil {
		return nil, conversionError(-1, -1, "config_nil")
	}
	apiKey := strings.TrimSpace(config.APIKey)
	if apiKey == "" {
		return nil, conversionError(-1, -1, "api_key_missing")
	}
	modelID := strings.TrimSpace(config.Model)
	if modelID == "" {
		return nil, conversionError(-1, -1, "model_missing")
	}
	endpoint, err := responsesEndpoint(config.BaseURL)
	if err != nil {
		return nil, err
	}
	maxOutputTokens, err := configuredMaxOutputTokens(config.MaxTokens, config.MaxOutputTokens)
	if err != nil {
		return nil, err
	}
	if maxOutputTokens != nil && *maxOutputTokens <= 0 {
		return nil, conversionError(-1, -1, "max_output_tokens_invalid")
	}
	if config.Temperature != nil && (*config.Temperature < 0 || *config.Temperature > 2) {
		return nil, conversionError(-1, -1, "temperature_out_of_range")
	}
	if config.TopP != nil && (*config.TopP < 0 || *config.TopP > 1) {
		return nil, conversionError(-1, -1, "top_p_out_of_range")
	}
	if config.TopLogProbs != nil && (*config.TopLogProbs < 0 || *config.TopLogProbs > 20) {
		return nil, conversionError(-1, -1, "top_logprobs_out_of_range")
	}
	if config.ReasoningEffort != "" && !validReasoningEffort(config.ReasoningEffort) {
		return nil, conversionError(-1, -1, "reasoning_effort_invalid")
	}
	textFormat, err := configuredTextFormat(config.TextFormat, config.ResponseFormatType)
	if err != nil {
		return nil, err
	}
	if textFormat != nil {
		if _, err := convertTextFormat(textFormat); err != nil {
			return nil, err
		}
	}
	if len(config.Stop) > 0 || config.PresencePenalty != nil || config.FrequencyPenalty != nil || config.LogProbs != nil {
		return nil, conversionError(-1, -1, "chat_completions_config_unsupported")
	}
	if err := validateUserID(config.UserID); err != nil {
		return nil, err
	}
	if config.Timeout < 0 {
		return nil, conversionError(-1, -1, "timeout_invalid")
	}
	maxEventBytes := config.MaxSSEEventBytes
	if maxEventBytes == 0 {
		maxEventBytes = defaultMaxSSEEventBytes
	}
	if maxEventBytes < 1024 || maxEventBytes > maxResponseBytes {
		return nil, conversionError(-1, -1, "max_sse_event_bytes_out_of_range")
	}

	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = newDefaultHTTPClient(config.Timeout)
	}
	return &Model{
		httpClient:             httpClient,
		endpoint:               endpoint,
		apiKey:                 apiKey,
		model:                  modelID,
		maxOutputTokens:        cloneInt(maxOutputTokens),
		temperature:            cloneFloat32(config.Temperature),
		topP:                   cloneFloat32(config.TopP),
		topLogProbs:            cloneInt(config.TopLogProbs),
		reasoningEffort:        config.ReasoningEffort,
		textFormat:             cloneTextFormat(textFormat),
		userID:                 config.UserID,
		maxSSEEventBytes:       maxEventBytes,
		optimizeImageTransport: config.OptimizeImageTransport,
		application:            cloneApplication(config.Application),
	}, nil
}

// Generate invokes DeepSeek Responses without streaming.
func (m *Model) Generate(
	ctx context.Context,
	input []*schema.AgenticMessage,
	opts ...model.Option,
) (out *schema.AgenticMessage, err error) {
	ctx = callbacks.EnsureRunInfo(ctx, m.GetType(), components.ComponentOfAgenticModel)
	common, specific := m.options(opts...)
	req, err := buildResponseRequest(input, common, specific, false)
	if err != nil {
		return nil, err
	}
	if m.optimizeImageTransport {
		if err := optimizeResponseImages(ctx, req); err != nil {
			return nil, err
		}
	}
	body, err := marshalRequest(req)
	if err != nil {
		return nil, err
	}
	config := callbackConfig(req)
	ctx = callbacks.OnStart(ctx, &model.AgenticCallbackInput{
		Messages: input,
		Tools:    common.Tools,
		Config:   config,
	})
	defer func() {
		if err != nil {
			callbacks.OnError(ctx, err)
		}
	}()

	response, err := m.do(ctx, body, false)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, providerdiag.ResponseRetryAfter(response).Wrap(m.decodeAPIError(response))
	}
	raw, err := readBounded(response.Body, maxResponseBytes)
	if err != nil {
		return nil, err
	}
	var object responseObject
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, &ProtocolError{ReasonCode: "response_json_invalid"}
	}
	out, err = responseToAgentic(&object)
	if err != nil {
		return nil, err
	}
	callbacks.OnEnd(ctx, &model.AgenticCallbackOutput{
		Message:    out,
		Config:     config,
		TokenUsage: callbackTokenUsage(out.ResponseMeta),
	})
	return out, nil
}

// Stream invokes DeepSeek Responses with semantic SSE enabled.
func (m *Model) Stream(
	ctx context.Context,
	input []*schema.AgenticMessage,
	opts ...model.Option,
) (out *schema.StreamReader[*schema.AgenticMessage], err error) {
	ctx = callbacks.EnsureRunInfo(ctx, m.GetType(), components.ComponentOfAgenticModel)
	common, specific := m.options(opts...)
	req, err := buildResponseRequest(input, common, specific, true)
	if err != nil {
		return nil, err
	}
	if m.optimizeImageTransport {
		if err := optimizeResponseImages(ctx, req); err != nil {
			return nil, err
		}
	}
	body, err := marshalRequest(req)
	if err != nil {
		return nil, err
	}
	return m.streamRequest(ctx, input, common.Tools, req, body, false)
}

func (m *Model) streamRequest(ctx context.Context, input []*schema.AgenticMessage, tools []*schema.ToolInfo, req *responseRequest, body []byte, bounded bool) (out *schema.StreamReader[*schema.AgenticMessage], err error) {
	config := callbackConfig(req)
	ctx = callbacks.OnStart(ctx, &model.AgenticCallbackInput{
		Messages: input,
		Tools:    tools,
		Config:   config,
	})
	defer func() {
		if err != nil {
			callbacks.OnError(ctx, err)
		}
	}()

	response, err := m.doRequest(ctx, body, true, bounded) //nolint:bodyclose // parser goroutine owns and closes a successful stream body
	if err != nil {
		observeDiagnosticError(ctx, err)
		return nil, err
	}
	observeDiagnosticHeaders(ctx, response)
	if observer := providerdiag.FromContext(ctx); observer != nil {
		response.Body = &diagnosticBody{ReadCloser: response.Body, observer: observer}
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		defer response.Body.Close()
		err := providerdiag.ResponseRetryAfter(response).Wrap(m.decodeAPIError(response))
		observeDiagnosticError(ctx, err)
		return nil, err
	}
	mediaType, _, parseErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if parseErr != nil || mediaType != "text/event-stream" {
		response.Body.Close()
		err := &ProtocolError{ReasonCode: "stream_content_type_invalid"}
		observeDiagnosticError(ctx, err)
		return nil, err
	}

	callbackReader, callbackWriter := schema.Pipe[*model.AgenticCallbackOutput](1)
	go func() {
		defer response.Body.Close()
		defer callbackWriter.Close()
		defer func() {
			if recover() != nil {
				err := &ProtocolError{ReasonCode: "stream_parser_panic"}
				observeDiagnosticError(ctx, err)
				callbackWriter.Send(nil, err)
			}
		}()
		parse := func(reader io.Reader, limit int, send func(*schema.AgenticMessage) bool) error {
			return parseResponseStreamObserved(reader, limit, providerdiag.FromContext(ctx), send)
		}
		parseErr := parseReviewedStream(response.Body, m.maxSSEEventBytes, req.SafetyCheck != nil && req.SafetyCheck.Level == SafetyLevelHigh, parse, func(message *schema.AgenticMessage) bool {
			return callbackWriter.Send(&model.AgenticCallbackOutput{
				Message:    message,
				Config:     config,
				TokenUsage: callbackTokenUsage(message.ResponseMeta),
			}, nil)
		})
		if parseErr != nil {
			observeDiagnosticError(ctx, parseErr)
			callbackWriter.Send(nil, parseErr)
		}
	}()

	_, callbackStream := callbacks.OnEndWithStreamOutput(ctx, schema.StreamReaderWithConvert(
		callbackReader,
		func(src *model.AgenticCallbackOutput) (callbacks.CallbackOutput, error) {
			return src, nil
		},
	))
	out = schema.StreamReaderWithConvert(
		callbackStream,
		func(src callbacks.CallbackOutput) (*schema.AgenticMessage, error) {
			chunk, ok := src.(*model.AgenticCallbackOutput)
			if !ok || chunk == nil || chunk.Message == nil {
				return nil, &ProtocolError{ReasonCode: "callback_output_invalid"}
			}
			return chunk.Message, nil
		},
	)
	return out, nil
}

type diagnosticBody struct {
	io.ReadCloser
	observer *providerdiag.Observer
}

func (r *diagnosticBody) Read(p []byte) (int, error) {
	r.observer.Transport("body")
	n, err := r.ReadCloser.Read(p)
	if r.observer != nil {
		r.observer.Body(n)
	}
	return n, err
}

func observeDiagnosticHeaders(ctx context.Context, response *http.Response) {
	if observer := providerdiag.FromContext(ctx); observer != nil && response != nil {
		observer.Headers(response.StatusCode, providerdiag.HashIdentifier(requestID(response.Header)))
	}
}

func observeDiagnosticError(ctx context.Context, err error) {
	observer := providerdiag.FromContext(ctx)
	if observer == nil || err == nil {
		return
	}
	var transport *transportError
	var protocol *ProtocolError
	var api *APIError
	if errors.As(err, &transport) {
		observer.Transport(diagnosticPhase(transport.phase))
	}
	switch {
	case errors.Is(err, context.Canceled):
		observer.Terminate("canceled")
	case errors.Is(err, context.DeadlineExceeded):
		observer.Terminate("deadline_exceeded")
	case transport != nil:
		observer.Terminate("transport_error")
	case errors.As(err, &protocol):
		observer.Terminate("protocol_error")
	case errors.As(err, &api):
		observer.Terminate("api_error")
	default:
		observer.Terminate("protocol_error")
	}
}

func diagnosticPhase(phase transportPhase) string {
	switch phase {
	case transportPhaseDNS:
		return "dns"
	case transportPhaseConnect:
		return "connect"
	case transportPhaseTLS:
		return "tls"
	case transportPhaseUpload:
		return "upload"
	case transportPhaseRequestSent:
		return "request_sent"
	case transportPhaseHeaders:
		return "headers"
	case transportPhaseBody:
		return "body"
	default:
		return ""
	}
}

// GetType identifies the provider transport used by Eino callbacks.
func (m *Model) GetType() string {
	return modelType
}

// IsCallbacksEnabled reports that Generate and Stream emit Eino callbacks.
func (m *Model) IsCallbacksEnabled() bool {
	return true
}

func (m *Model) options(opts ...model.Option) (*model.Options, *callOptions) {
	modelID := m.model
	common := model.GetCommonOptions(&model.Options{
		Model:       &modelID,
		MaxTokens:   cloneInt(m.maxOutputTokens),
		Temperature: cloneFloat32(m.temperature),
		TopP:        cloneFloat32(m.topP),
	}, opts...)
	specific := model.GetImplSpecificOptions(&callOptions{
		reasoningEffort: m.reasoningEffort,
		textFormat:      cloneTextFormat(m.textFormat),
		userID:          stringPointer(m.userID),
		topLogProbs:     cloneInt(m.topLogProbs),
		application:     cloneApplication(m.application),
	}, opts...)
	return common, specific
}

func (m *Model) do(ctx context.Context, body []byte, stream bool) (*http.Response, error) {
	return m.doRequest(ctx, body, stream, false)
}

func (m *Model) doRequest(ctx context.Context, body []byte, stream, bounded bool) (*http.Response, error) {
	var phase atomic.Uint32
	setPhase := func(value transportPhase) {
		for previous := phase.Load(); uint32(value) > previous; previous = phase.Load() {
			if phase.CompareAndSwap(previous, uint32(value)) {
				return
			}
		}
	}
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { setPhase(transportPhaseDNS) },
		ConnectStart:      func(string, string) { setPhase(transportPhaseConnect) },
		TLSHandshakeStart: func() { setPhase(transportPhaseTLS) },
		GotConn:           func(httptrace.GotConnInfo) { setPhase(transportPhaseUpload) },
		WroteHeaders:      func() { setPhase(transportPhaseUpload) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				setPhase(transportPhaseRequestSent)
			}
		},
		GotFirstResponseByte: func() { setPhase(transportPhaseHeaders) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, &ProtocolError{ReasonCode: "request_build_failed"}
	}
	req.Header.Set("Authorization", "Bearer "+m.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	client := m.httpClient
	if bounded {
		// Disable body replay and redirect-driven second requests. Opaque custom
		// transports were rejected when preparing this exact wire body.
		req.GetBody = nil
		copied := *client
		copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &copied
	}
	response, err := client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, &transportError{err: ctxErr, phase: transportPhase(phase.Load())}
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Err != nil {
			err = urlErr.Err
		}
		return nil, &transportError{err: err, phase: transportPhase(phase.Load())}
	}
	return response, nil
}

func responsesEndpoint(baseURL string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", conversionError(-1, -1, "base_url_invalid")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", conversionError(-1, -1, "base_url_invalid")
	}
	cleanedPath := strings.TrimSuffix(parsed.Path, "/")
	if !strings.HasSuffix(cleanedPath, "/responses") {
		cleanedPath = path.Join(cleanedPath, "responses")
	}
	if !strings.HasPrefix(cleanedPath, "/") {
		cleanedPath = "/" + cleanedPath
	}
	parsed.Path = cleanedPath
	parsed.RawPath = ""
	return parsed.String(), nil
}

func marshalRequest(req *responseRequest) ([]byte, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, &ProtocolError{ReasonCode: "request_json_invalid"}
	}
	if len(body) > maxRequestBytes {
		return nil, conversionError(-1, -1, "request_body_too_large")
	}
	return body, nil
}

func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, &ProtocolError{ReasonCode: "response_read_failed"}
	}
	if int64(len(raw)) > limit {
		return nil, &ProtocolError{ReasonCode: "response_body_too_large"}
	}
	return raw, nil
}

func (m *Model) decodeAPIError(response *http.Response) error {
	raw, readErr := readBounded(response.Body, maxErrorBytes)
	if readErr != nil {
		return &APIError{StatusCode: response.StatusCode, RequestID: requestID(response.Header)}
	}
	var envelope struct {
		Error struct {
			Code    json.RawMessage `json:"code"`
			Type    string          `json:"type"`
			Message string          `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &envelope)
	code := rawScalar(envelope.Error.Code)
	if code == "" {
		code = envelope.Error.Type
	}
	message := redactExact(envelope.Error.Message, m.apiKey, m.endpoint)
	return &APIError{
		StatusCode: response.StatusCode,
		Code:       boundedText(code, 128),
		Message:    boundedText(message, 1024),
		RequestID:  requestID(response.Header),
	}
}

func redactExact(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "[redacted]")
		}
	}
	return value
}

func rawScalar(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

func requestID(header http.Header) string {
	for _, key := range []string{"x-request-id", "request-id", "cf-ray"} {
		if value := strings.TrimSpace(header.Get(key)); value != "" {
			return boundedText(value, 256)
		}
	}
	return ""
}

func callbackConfig(req *responseRequest) *model.AgenticConfig {
	config := &model.AgenticConfig{Model: req.Model}
	if req.MaxOutputTokens != nil {
		config.MaxTokens = *req.MaxOutputTokens
	}
	if req.Temperature != nil {
		config.Temperature = *req.Temperature
	}
	if req.TopP != nil {
		config.TopP = *req.TopP
	}
	return config
}

func callbackTokenUsage(meta *schema.AgenticResponseMeta) *model.TokenUsage {
	if meta == nil || meta.TokenUsage == nil {
		return nil
	}
	return &model.TokenUsage{
		PromptTokens: meta.TokenUsage.PromptTokens,
		PromptTokenDetails: model.PromptTokenDetails{
			CachedTokens: meta.TokenUsage.PromptTokenDetails.CachedTokens,
		},
		CompletionTokens: meta.TokenUsage.CompletionTokens,
		CompletionTokensDetails: model.CompletionTokensDetails{
			ReasoningTokens: meta.TokenUsage.CompletionTokensDetails.ReasoningTokens,
		},
		TotalTokens: meta.TokenUsage.TotalTokens,
	}
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneFloat32(value *float32) *float32 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func stringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func configuredMaxOutputTokens(legacy, exact *int) (*int, error) {
	if legacy != nil && exact != nil {
		return nil, conversionError(-1, -1, "max_tokens_ambiguous")
	}
	if exact != nil {
		return exact, nil
	}
	return legacy, nil
}

func configuredTextFormat(exact *TextFormat, legacy ResponseFormatType) (*TextFormat, error) {
	if exact != nil && legacy != "" {
		return nil, conversionError(-1, -1, "text_format_ambiguous")
	}
	if exact != nil {
		return cloneTextFormat(exact), nil
	}
	switch legacy {
	case "":
		return nil, nil
	case ResponseFormatTypeText:
		return &TextFormat{Type: TextFormatText}, nil
	case ResponseFormatTypeJSONObject:
		return &TextFormat{Type: TextFormatJSONObject}, nil
	default:
		return nil, conversionError(-1, -1, "response_format_type_invalid")
	}
}
