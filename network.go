package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func newHTTPClient(proxy ProxySettings, timeout time.Duration) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxIdleConns = 16
	transport.MaxIdleConnsPerHost = 8
	transport.IdleConnTimeout = 90 * time.Second

	switch proxy.Mode {
	case "system", "":
		transport.Proxy = systemProxyFunc()
	case "manual":
		proxyURL, err := parseProxyURL(proxy)
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	case "direct":
		transport.Proxy = nil
	default:
		return nil, fmt.Errorf("不支持的代理模式 %q", proxy.Mode)
	}

	return &http.Client{Transport: transport, Timeout: timeout}, nil
}

func parseProxyURL(proxy ProxySettings) (*url.URL, error) {
	raw := strings.TrimSpace(proxy.URL)
	if raw == "" {
		return nil, fmt.Errorf("HTTP 代理地址不能为空")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("HTTP 代理地址无效：%w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("代理协议必须是 http 或 https")
	}
	if parsed.Hostname() == "" {
		return nil, fmt.Errorf("HTTP 代理缺少主机地址")
	}
	if proxy.Username != "" {
		if proxy.Password != "" {
			parsed.User = url.UserPassword(proxy.Username, proxy.Password)
		} else {
			parsed.User = url.User(proxy.Username)
		}
	}
	return parsed, nil
}

func testGeminiConnection(ctx context.Context, settings Settings) (ConnectionTestResult, error) {
	client, err := newHTTPClient(settings.Proxy, 12*time.Second)
	if err != nil {
		return ConnectionTestResult{}, err
	}
	endpoint := "https://generativelanguage.googleapis.com/v1beta/models"
	if settings.APIKey != "" {
		endpoint += "?key=" + url.QueryEscape(settings.APIKey)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ConnectionTestResult{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ConnectionTestResult{}, fmt.Errorf("连接失败：%w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode == http.StatusProxyAuthRequired {
		return ConnectionTestResult{}, fmt.Errorf("代理认证失败（HTTP 407）")
	}
	if resp.StatusCode >= 500 {
		return ConnectionTestResult{}, fmt.Errorf("Gemini 服务返回 %s", resp.Status)
	}
	if resp.StatusCode >= 400 && settings.APIKey != "" {
		message := strings.TrimSpace(string(body))
		if len(message) > 240 {
			message = message[:240]
		}
		return ConnectionTestResult{OK: false, Message: fmt.Sprintf("网络可达，但 Gemini 拒绝了请求：%s %s", resp.Status, message)}, nil
	}
	return ConnectionTestResult{OK: true, Message: "已通过当前网络配置成功连接 Gemini。"}, nil
}
