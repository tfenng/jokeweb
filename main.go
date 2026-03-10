package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

//go:embed templates/*.html
var embeddedTemplates embed.FS

type apiResponse struct {
	Joke        string `json:"joke"`
	Model       string `json:"model"`
	ElapsedMS   int64  `json:"elapsed_ms"`
	Thinking    string `json:"thinking,omitempty"`
	RawID       string `json:"raw_id,omitempty"`
	PromptTok   int64  `json:"prompt_tokens,omitempty"`
	CompleteTok int64  `json:"completion_tokens,omitempty"`
	TotalTok    int64  `json:"total_tokens,omitempty"`
}

type llmResponse struct {
	ID      string      `json:"id"`
	Model   string      `json:"model"`
	Choices []llmChoice `json:"choices"`
	Usage   llmUsage    `json:"usage"`
	Error   *llmError   `json:"error"`
}

type llmChoice struct {
	Message llmMessage `json:"message"`
}

type llmMessage struct {
	Content          any `json:"content"`
	Reasoning        any `json:"reasoning"`
	ReasoningContent any `json:"reasoning_content"`
}

type llmUsage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
}

type llmError struct {
	Message  string           `json:"message"`
	Code     any              `json:"code"`
	Metadata llmErrorMetadata `json:"metadata"`
}

type llmErrorMetadata struct {
	Raw          string `json:"raw"`
	ProviderName string `json:"provider_name"`
}

type appConfig struct {
	API apiConfig `yaml:"api"`
}

type apiConfig struct {
	URL            string            `yaml:"url"`
	APIKey         string            `yaml:"api_key"`
	Model          string            `yaml:"model"`
	Prompt         string            `yaml:"prompt"`
	TimeoutSeconds int               `yaml:"timeout_seconds"`
	MaxRetries     int               `yaml:"max_retries"`
	ExtraHeaders   map[string]string `yaml:"extra_headers"`
}

type chatCompletionRequest struct {
	Model    string                `json:"model"`
	Messages []chatCompletionInput `json:"messages"`
}

type chatCompletionInput struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type appServer struct {
	config     appConfig
	configPath string
	httpClient *http.Client
}

var unsafeBrowserPorts = map[int]struct{}{
	1: {}, 7: {}, 9: {}, 11: {}, 13: {}, 15: {}, 17: {}, 19: {}, 20: {}, 21: {}, 22: {}, 23: {}, 25: {},
	37: {}, 42: {}, 43: {}, 53: {}, 77: {}, 79: {}, 87: {}, 95: {}, 101: {}, 102: {}, 103: {}, 104: {},
	109: {}, 110: {}, 111: {}, 113: {}, 115: {}, 117: {}, 119: {}, 123: {}, 135: {}, 137: {}, 139: {},
	143: {}, 161: {}, 179: {}, 389: {}, 427: {}, 465: {}, 512: {}, 513: {}, 514: {}, 515: {}, 526: {},
	530: {}, 531: {}, 532: {}, 540: {}, 548: {}, 554: {}, 556: {}, 563: {}, 587: {}, 601: {}, 636: {},
	989: {}, 990: {}, 993: {}, 995: {}, 1719: {}, 1720: {}, 1723: {}, 2049: {}, 3659: {}, 4045: {},
	5060: {}, 5061: {}, 6000: {}, 6566: {}, 6665: {}, 6666: {}, 6667: {}, 6668: {}, 6669: {}, 6697: {},
	10080: {},
}

func main() {
	gin.SetMode(gin.ReleaseMode)

	configPath, config, err := loadConfig()
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}

	serverApp := newAppServer(config, configPath)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())

	parsedTemplates, err := loadTemplates()
	if err != nil {
		log.Fatalf("load templates failed: %v", err)
	}
	router.SetHTMLTemplate(parsedTemplates)

	router.GET("/", func(c *gin.Context) {
		c.HTML(http.StatusOK, "index.html", gin.H{
			"title": "极简笑话",
		})
	})

	router.GET("/api/joke", func(c *gin.Context) {
		resp, err := serverApp.fetchJoke(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error": err.Error(),
			})
			return
		}

		c.JSON(http.StatusOK, resp)
	})

	port, err := resolvePort(os.Args[1:], os.Getenv("PORT"))
	if err != nil {
		panic(err)
	}

	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("listen failed on port %s: %v", port, err)
	}

	logStartup(listener, serverApp)

	server := &http.Server{
		Handler: router,
	}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server stopped: %v", err)
	}
}

func newAppServer(config appConfig, configPath string) *appServer {
	return &appServer{
		config:     config,
		configPath: configPath,
		httpClient: &http.Client{},
	}
}

func (a *appServer) fetchJoke(parent context.Context) (*apiResponse, error) {
	timeoutSeconds := a.config.API.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 45
	}

	ctx, cancel := context.WithTimeout(parent, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	start := time.Now()
	var lastErr error
	retries := a.config.API.MaxRetries
	if retries <= 0 {
		retries = 1
	}

	for attempt := 1; attempt <= retries; attempt++ {
		output, err := a.requestJoke(ctx)
		if err == nil {
			parsed, parseErr := parseLLMResponse(output)
			if parseErr == nil {
				parsed.ElapsedMS = time.Since(start).Milliseconds()
				return parsed, nil
			}
			lastErr = parseErr
		} else {
			lastErr = err
		}

		if attempt < retries {
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("upstream request timed out after %s", time.Since(start).Round(time.Millisecond))
			case <-time.After(350 * time.Millisecond):
			}
		}
	}

	if ctx.Err() != nil {
		return nil, fmt.Errorf("upstream request timed out after %s", time.Since(start).Round(time.Millisecond))
	}
	return nil, lastErr
}

func (a *appServer) requestJoke(ctx context.Context) ([]byte, error) {
	body := chatCompletionRequest{
		Model: a.config.API.Model,
		Messages: []chatCompletionInput{
			{
				Role:    "user",
				Content: a.config.API.Prompt,
			},
		},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request failed: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.config.API.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build upstream request failed: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+a.config.API.APIKey)
	req.Header.Set("Content-Type", "application/json")
	for key, value := range a.config.API.ExtraHeaders {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			continue
		}
		req.Header.Set(key, value)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request upstream failed: %w", err)
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read upstream response failed: %w", err)
	}

	return responseBody, nil
}

func parseLLMResponse(raw []byte) (*apiResponse, error) {
	var payload llmResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON from upstream: %w", err)
	}

	if payload.Error != nil && payload.Error.Message != "" {
		provider := strings.TrimSpace(payload.Error.Metadata.ProviderName)
		rawMessage := strings.TrimSpace(payload.Error.Metadata.Raw)

		var details []string
		if provider != "" {
			details = append(details, "provider="+provider)
		}
		if rawMessage != "" {
			details = append(details, "raw="+rawMessage)
		}

		if len(details) > 0 {
			return nil, fmt.Errorf("%s (%s)", payload.Error.Message, strings.Join(details, ", "))
		}
		return nil, errors.New(payload.Error.Message)
	}

	if len(payload.Choices) == 0 {
		return nil, errors.New("no choices returned from upstream")
	}

	msg := payload.Choices[0].Message
	joke := flattenText(msg.Content)
	if joke == "" {
		return nil, errors.New("empty joke content in response")
	}

	thinking := flattenText(msg.Reasoning)
	if thinking == "" {
		thinking = flattenText(msg.ReasoningContent)
	}

	return &apiResponse{
		Joke:        joke,
		Model:       payload.Model,
		Thinking:    thinking,
		RawID:       payload.ID,
		PromptTok:   payload.Usage.PromptTokens,
		CompleteTok: payload.Usage.CompletionTokens,
		TotalTok:    payload.Usage.TotalTokens,
	}, nil
}

func flattenText(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case []any:
		parts := make([]string, 0, len(val))
		for _, item := range val {
			text := flattenText(item)
			if text != "" {
				parts = append(parts, text)
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	case map[string]any:
		if text := flattenText(val["text"]); text != "" {
			return text
		}
		if text := flattenText(val["content"]); text != "" {
			return text
		}
		if text := flattenText(val["reasoning"]); text != "" {
			return text
		}
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(val))
	}
}

func resolvePort(args []string, envPort string) (string, error) {
	port := "8080"
	if strings.TrimSpace(envPort) != "" {
		port = strings.TrimSpace(envPort)
	}
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		port = strings.TrimSpace(args[0])
	}

	num, err := strconv.Atoi(port)
	if err != nil || num < 1 || num > 65535 {
		return "", fmt.Errorf("invalid port %q", port)
	}
	if _, blocked := unsafeBrowserPorts[num]; blocked {
		return "", fmt.Errorf("port %q is blocked by browsers (ERR_UNSAFE_PORT), use a safe port like 8080, 8088, 8888, or 16666", port)
	}

	return port, nil
}

func loadTemplates() (*template.Template, error) {
	tmplFS, err := fs.Sub(embeddedTemplates, "templates")
	if err != nil {
		return nil, err
	}
	return template.New("").ParseFS(tmplFS, "*.html")
}

func loadConfig() (string, appConfig, error) {
	configPath, err := resolveConfigPath()
	if err != nil {
		return "", appConfig{}, err
	}

	content, err := os.ReadFile(configPath)
	if err != nil {
		return "", appConfig{}, fmt.Errorf("read config failed: %w", err)
	}

	var config appConfig
	if err := yaml.Unmarshal(content, &config); err != nil {
		return "", appConfig{}, fmt.Errorf("parse config failed: %w", err)
	}

	if err := validateConfig(config); err != nil {
		return "", appConfig{}, err
	}

	return configPath, config, nil
}

func resolveConfigPath() (string, error) {
	execPath, err := os.Executable()
	if err != nil {
		return "", err
	}
	execDir := filepath.Dir(execPath)

	candidates := []string{
		"config.yaml",
		filepath.Join(execDir, "config.yaml"),
		filepath.Join(execDir, "..", "config.yaml"),
	}

	for _, candidate := range candidates {
		absPath, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		info, err := os.Stat(absPath)
		if err == nil && !info.IsDir() {
			return absPath, nil
		}
	}

	return "", fmt.Errorf("config.yaml not found; checked %s", strings.Join(candidates, ", "))
}

func validateConfig(config appConfig) error {
	if strings.TrimSpace(config.API.URL) == "" {
		return errors.New("config api.url is required")
	}
	if strings.TrimSpace(config.API.APIKey) == "" {
		return errors.New("config api.api_key is required")
	}
	if strings.TrimSpace(config.API.Model) == "" {
		return errors.New("config api.model is required")
	}
	if strings.TrimSpace(config.API.Prompt) == "" {
		return errors.New("config api.prompt is required")
	}
	return nil
}

func logStartup(listener net.Listener, app *appServer) {
	addr := listener.Addr().String()
	port := ""
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		port = strconv.Itoa(tcpAddr.Port)
	}
	if port == "" {
		_, port, _ = net.SplitHostPort(addr)
	}

	log.Printf("jokeweb started")
	log.Printf("listen: %s", addr)
	log.Printf("local: http://127.0.0.1:%s", port)
	log.Printf("local: http://localhost:%s", port)
	for _, ip := range localIPv4s() {
		log.Printf("lan:   http://%s:%s", ip, port)
	}
	log.Printf("config: %s", app.configPath)
	log.Printf("model:  %s", app.config.API.Model)
}

func localIPv4s() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}

	seen := make(map[string]struct{})
	var ips []string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
			continue
		}
		ip := ipNet.IP.To4()
		if ip == nil {
			continue
		}
		ipStr := ip.String()
		if _, exists := seen[ipStr]; exists {
			continue
		}
		seen[ipStr] = struct{}{}
		ips = append(ips, ipStr)
	}
	return ips
}
