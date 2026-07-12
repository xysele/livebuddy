package main

import "testing"

func TestParseProxyURL(t *testing.T) {
	proxyURL, err := parseProxyURL(ProxySettings{URL: "127.0.0.1:7890", Username: "user", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if proxyURL.Scheme != "http" || proxyURL.Host != "127.0.0.1:7890" {
		t.Fatalf("unexpected proxy URL: %s", proxyURL)
	}
	if password, ok := proxyURL.User.Password(); !ok || password != "secret" {
		t.Fatal("proxy password was not applied")
	}
}

func TestParseProxyURLRejectsSOCKS(t *testing.T) {
	if _, err := parseProxyURL(ProxySettings{URL: "socks5://127.0.0.1:1080"}); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
}
