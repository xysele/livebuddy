package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const geminiLiveModel = "models/gemini-3.5-live-translate-preview"

type GeminiCallbacks struct {
	OnInputTranscript  func(text, language string)
	OnOutputTranscript func(text, language string)
	OnAudio            func(data []byte)
	OnStatus           func(message string)
	OnError            func(err error)
}

type GeminiClient struct {
	settings  Settings
	callbacks GeminiCallbacks
	conn      *websocket.Conn
	ctx       context.Context
	cancel    context.CancelFunc
	send      chan []byte
	closeOnce sync.Once
}

func NewGeminiClient(settings Settings, callbacks GeminiCallbacks) *GeminiClient {
	return &GeminiClient{
		settings:  settings,
		callbacks: callbacks,
		send:      make(chan []byte, 32),
	}
}

func (c *GeminiClient) Connect(parent context.Context) error {
	if strings.TrimSpace(c.settings.APIKey) == "" {
		return errors.New("请先配置 Gemini API Key")
	}
	httpClient, err := newHTTPClient(c.settings.Proxy, 15*time.Second)
	if err != nil {
		return err
	}
	c.ctx, c.cancel = context.WithCancel(parent)
	endpoint := "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=" + url.QueryEscape(c.settings.APIKey)
	conn, response, err := websocket.Dial(c.ctx, endpoint, &websocket.DialOptions{HTTPClient: httpClient})
	if err != nil {
		if response != nil {
			return fmt.Errorf("Gemini WebSocket failed: %s: %w", response.Status, err)
		}
		return fmt.Errorf("Gemini WebSocket failed: %w", err)
	}
	c.conn = conn
	c.conn.SetReadLimit(8 << 20)
	c.status("Gemini 连接已建立")

	if err := c.writeJSON(c.ctx, map[string]any{"setup": c.setupMessage()}); err != nil {
		c.Close()
		return err
	}
	setupCtx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	for {
		_, payload, err := c.conn.Read(setupCtx)
		if err != nil {
			c.Close()
			return fmt.Errorf("Gemini setup failed: %w", err)
		}
		var root map[string]any
		if err := json.Unmarshal(payload, &root); err != nil {
			continue
		}
		if serverErr := extractServerError(root); serverErr != nil {
			c.Close()
			return serverErr
		}
		if _, ok := root["setupComplete"]; ok {
			break
		}
		c.handle(root)
	}

	c.status("Gemini 会话已就绪")
	go c.writeLoop()
	go c.readLoop()
	return nil
}

func (c *GeminiClient) setupMessage() map[string]any {
	setup := map[string]any{
		"model": geminiLiveModel,
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"translationConfig": map[string]any{
				"targetLanguageCode": c.settings.TargetLanguageCode,
				"echoTargetLanguage": c.settings.EchoTargetLanguage,
			},
		},
		"inputAudioTranscription":  map[string]any{},
		"outputAudioTranscription": map[string]any{},
		"contextWindowCompression": map[string]any{
			"triggerTokens": "0",
			"slidingWindow": map[string]any{"targetTokens": "0"},
		},
	}
	if prompt := strings.TrimSpace(c.settings.UserPrompt); prompt != "" {
		setup["systemInstruction"] = map[string]any{"parts": []map[string]string{{"text": prompt}}}
	}
	return setup
}

func (c *GeminiClient) SendAudio(data []byte) bool {
	if len(data) == 0 || c.ctx == nil {
		return false
	}
	copyOfData := append([]byte(nil), data...)
	select {
	case c.send <- copyOfData:
		return true
	default:
		c.status("音频发送队列已满，已丢弃一个分片")
		return false
	}
}

func (c *GeminiClient) writeLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case audio := <-c.send:
			message := map[string]any{
				"realtimeInput": map[string]any{
					"audio": map[string]string{
						"data":     base64.StdEncoding.EncodeToString(audio),
						"mimeType": "audio/pcm;rate=16000",
					},
				},
			}
			writeCtx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
			err := c.writeJSON(writeCtx, message)
			cancel()
			if err != nil && c.ctx.Err() == nil {
				c.fail(fmt.Errorf("send audio: %w", err))
				return
			}
		}
	}
}

func (c *GeminiClient) readLoop() {
	for {
		_, payload, err := c.conn.Read(c.ctx)
		if err != nil {
			if c.ctx.Err() == nil {
				c.fail(fmt.Errorf("Gemini disconnected: %w", err))
			}
			return
		}
		var root map[string]any
		if err := json.Unmarshal(payload, &root); err != nil {
			c.status("Gemini 返回了无效数据")
			continue
		}
		if err := extractServerError(root); err != nil {
			c.fail(err)
			continue
		}
		c.handle(root)
	}
}

func (c *GeminiClient) handle(root map[string]any) {
	content, _ := root["serverContent"].(map[string]any)
	if content == nil {
		return
	}
	if input, _ := content["inputTranscription"].(map[string]any); input != nil && c.callbacks.OnInputTranscript != nil {
		c.callbacks.OnInputTranscript(stringValue(input["text"]), stringValue(input["languageCode"]))
	}
	if output, _ := content["outputTranscription"].(map[string]any); output != nil && c.callbacks.OnOutputTranscript != nil {
		c.callbacks.OnOutputTranscript(stringValue(output["text"]), stringValue(output["languageCode"]))
	}
	modelTurn, _ := content["modelTurn"].(map[string]any)
	parts, _ := modelTurn["parts"].([]any)
	for _, rawPart := range parts {
		part, _ := rawPart.(map[string]any)
		if text := stringValue(part["text"]); text != "" && c.callbacks.OnOutputTranscript != nil {
			c.callbacks.OnOutputTranscript(text, "")
		}
		inline, _ := part["inlineData"].(map[string]any)
		if encoded := stringValue(inline["data"]); encoded != "" && c.callbacks.OnAudio != nil {
			if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
				c.callbacks.OnAudio(decoded)
			}
		}
	}
}

func (c *GeminiClient) writeJSON(ctx context.Context, value any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.conn.Write(ctx, websocket.MessageText, payload)
}

func (c *GeminiClient) Close() {
	c.closeOnce.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
		if c.conn != nil {
			_ = c.conn.Close(websocket.StatusNormalClosure, "session stopped")
		}
	})
}

func (c *GeminiClient) status(message string) {
	if c.callbacks.OnStatus != nil {
		c.callbacks.OnStatus(message)
	}
}

func (c *GeminiClient) fail(err error) {
	if c.callbacks.OnError != nil {
		c.callbacks.OnError(err)
	}
}

func extractServerError(root map[string]any) error {
	serverError, _ := root["error"].(map[string]any)
	if serverError == nil {
		return nil
	}
	message := stringValue(serverError["message"])
	if message == "" {
		message = "unknown Gemini error"
	}
	return errors.New(message)
}

func stringValue(value any) string {
	result, _ := value.(string)
	return strings.TrimSpace(result)
}
