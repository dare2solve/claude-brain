// Package llm provides LLM adapter implementations for the multi-agent framework.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"

	openmultiagent "open-multi-agent"
)

const (
	copilotTokenURL   = "https://api.github.com/copilot_internal/v2/token"
	deviceCodeURL     = "https://github.com/login/device/code"
	pollURL           = "https://github.com/login/oauth/access_token"
	copilotClientID   = "Iv1.b507a08c87ecfe98"
	copilotBaseURL    = "https://api.githubcopilot.com"
)

var copilotHeaders = map[string]string{
	"Copilot-Integration-Id":  "vscode-chat",
	"Editor-Version":          "vscode/1.100.0",
	"Editor-Plugin-Version":   "copilot-chat/0.42.2",
}

// DeviceCodeCallback is called when the OAuth2 device flow needs the user to authorize.
type DeviceCodeCallback func(verificationURI, userCode string)

// defaultDeviceCodeCallback prints the verification URI and user code to stdout.
var defaultDeviceCodeCallback DeviceCodeCallback = func(uri, code string) {
	fmt.Printf("\n┌─────────────────────────────────────────────┐\n")
	fmt.Printf("│  GitHub Copilot — Sign in                    │\n")
	fmt.Printf("│                                              │\n")
	fmt.Printf("│  Open:  %-35s│\n", uri)
	fmt.Printf("│  Code:  %-35s│\n", code)
	fmt.Printf("└─────────────────────────────────────────────┘\n\n")
}

// CopilotAdapter implements LLMAdapter backed by the GitHub Copilot API.
type CopilotAdapter struct {
	githubToken    string
	cachedToken    string
	tokenExpiresAt int64
	refreshMu      sync.Mutex
	refreshPromise chan struct{}
	onDeviceCode   DeviceCodeCallback
}

// NewCopilotAdapter creates a CopilotAdapter.
// apiKey can be a GitHub token; falls back to GITHUB_COPILOT_TOKEN / GITHUB_TOKEN env vars.
func NewCopilotAdapter(apiKey string) *CopilotAdapter {
	if apiKey == "" {
		apiKey = os.Getenv("GITHUB_COPILOT_TOKEN")
	}
	if apiKey == "" {
		apiKey = os.Getenv("GITHUB_TOKEN")
	}
	return &CopilotAdapter{
		githubToken:  apiKey,
		onDeviceCode: defaultDeviceCodeCallback,
	}
}

func (c *CopilotAdapter) AdapterName() string { return "copilot" }

func (c *CopilotAdapter) getSessionToken() (string, error) {
	now := time.Now().Unix()
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if c.cachedToken != "" && c.tokenExpiresAt-60 > now {
		return c.cachedToken, nil
	}
	return c.doRefresh()
}

func (c *CopilotAdapter) doRefresh() (string, error) {
	if c.githubToken == "" {
		tok, err := deviceCodeLogin(c.onDeviceCode)
		if err != nil {
			return "", err
		}
		c.githubToken = tok
	}
	resp, err := fetchCopilotToken(c.githubToken)
	if err != nil {
		return "", err
	}
	c.cachedToken = resp.Token
	c.tokenExpiresAt = resp.ExpiresAt
	return resp.Token, nil
}

func (c *CopilotAdapter) createClient() (*openai.Client, error) {
	token, err := c.getSessionToken()
	if err != nil {
		return nil, err
	}
	opts := []option.RequestOption{
		option.WithAPIKey(token),
		option.WithBaseURL(copilotBaseURL),
	}
	for k, v := range copilotHeaders {
		opts = append(opts, option.WithHeader(k, v))
	}
	client := openai.NewClient(opts...)
	return client, nil
}

// Chat sends a synchronous chat request via the Copilot endpoint.
func (c *CopilotAdapter) Chat(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) (*openmultiagent.LLMResponse, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}
	openAIMessages := BuildOpenAIMessageList(messages, options.SystemPrompt)
	params := openai.ChatCompletionNewParams{
		Model:    openai.F(openai.ChatModel(options.Model)),
		Messages: openai.F(openAIMessages),
	}
	if options.MaxTokens > 0 {
		params.MaxTokens = openai.F(int64(options.MaxTokens))
	}
	if options.Temperature != nil {
		params.Temperature = openai.F(*options.Temperature)
	}
	if len(options.Tools) > 0 {
		tools := make([]openai.ChatCompletionToolParam, len(options.Tools))
		for i, t := range options.Tools {
			tools[i] = ToOpenAITool(t)
		}
		params.Tools = openai.F(tools)
	}

	completion, err := client.Chat.Completions.New(context.Background(), params)
	if err != nil {
		return nil, err
	}
	return FromOpenAICompletion(*completion)
}

// Stream sends a streaming chat request via the Copilot endpoint.
func (c *CopilotAdapter) Stream(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) <-chan openmultiagent.StreamEvent {
	ch := make(chan openmultiagent.StreamEvent, 32)
	go func() {
		defer close(ch)
		client, err := c.createClient()
		if err != nil {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: err}
			return
		}
		// Reuse OpenAI stream logic with the copilot client.
		adapter := &OpenAIAdapter{client: client}
		for event := range adapter.Stream(messages, options) {
			ch <- event
		}
	}()
	return ch
}

// ---------------------------------------------------------------------------
// Auth helpers
// ---------------------------------------------------------------------------

type copilotTokenResponse struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
}

func fetchCopilotToken(githubToken string) (*copilotTokenResponse, error) {
	req, _ := http.NewRequest("GET", copilotTokenURL, nil)
	req.Header.Set("Authorization", "token "+githubToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GitHubCopilotChat/0.28.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("copilot token exchange failed (%d): %s", resp.StatusCode, string(body))
	}
	var result copilotTokenResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

type deviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
}

type pollResponse struct {
	AccessToken      string `json:"access_token"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func deviceCodeLogin(onDeviceCode DeviceCodeCallback) (string, error) {
	// Step 1: request device code
	formData := url.Values{"client_id": {copilotClientID}, "scope": {"copilot"}}
	req, _ := http.NewRequest("POST", deviceCodeURL, strings.NewReader(formData.Encode()))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var codeData deviceCodeResponse
	if err := json.Unmarshal(body, &codeData); err != nil {
		return "", err
	}

	// Step 2: prompt user
	onDeviceCode(codeData.VerificationURI, codeData.UserCode)

	// Step 3: poll
	interval := codeData.Interval
	if interval == 0 {
		interval = 5
	}
	deadline := time.Now().Add(time.Duration(codeData.ExpiresIn) * time.Second)

	for time.Now().Before(deadline) {
		time.Sleep(time.Duration(interval) * time.Second)

		pollData := url.Values{
			"client_id":   {copilotClientID},
			"device_code": {codeData.DeviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}
		preq, _ := http.NewRequest("POST", pollURL, strings.NewReader(pollData.Encode()))
		preq.Header.Set("Accept", "application/json")
		preq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		presp, err := http.DefaultClient.Do(preq)
		if err != nil {
			continue
		}
		pbody, _ := io.ReadAll(presp.Body)
		presp.Body.Close()
		var pd pollResponse
		if err := json.Unmarshal(pbody, &pd); err != nil {
			continue
		}
		if pd.AccessToken != "" {
			fmt.Println("✓ Authenticated with GitHub Copilot")
			return pd.AccessToken, nil
		}
		if pd.Error == "authorization_pending" {
			continue
		}
		if pd.Error == "slow_down" {
			time.Sleep(5 * time.Second)
			continue
		}
		return "", fmt.Errorf("OAuth device flow failed: %s — %s", pd.Error, pd.ErrorDescription)
	}
	return "", fmt.Errorf("device code expired. Please try again")
}
