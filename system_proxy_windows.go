//go:build windows

package main

import (
	"net/http"
	"net/url"

	"github.com/mattn/go-ieproxy"
)

// systemProxyFunc follows Windows Internet Settings, including static proxy,
// PAC script and automatic proxy discovery.
func systemProxyFunc() func(*http.Request) (*url.URL, error) {
	return ieproxy.GetProxyFunc()
}
